package eventfunction

import (
	"cmp"
	"context"
	"crypto/rand"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	functionType = "aws:lambda:Function"
	urlType      = "aws:lambda:Url"

	liveAlias      = "live"
	switchoverTime = 20 * time.Second
	latestVersion  = "$LATEST"
	maxMegabytes   = 250
	memoryMB       = 1024
	settleTimeout  = 3 * time.Minute
)

type Functions struct {
	account account.Account
	bucket  *account.Bucket
	client  *lambda.Client
	logs    compute.Logs
}

var _ compute.Service = (*Functions)(nil)

func New(a account.Account, bucket *account.Bucket) *Functions {
	return &Functions{account: a, bucket: bucket, client: lambda.NewFromConfig(a.Config), logs: compute.NewLogs(a.Config)}
}

func (f *Functions) LogGroups(app provider.AppID) []string {
	return []string{"/aws/lambda/" + naming.Function(app)}
}

func (f *Functions) Exists(ctx context.Context, app provider.AppID) (bool, error) {
	_, err := f.client.ListTags(ctx, &lambda.ListTagsInput{Resource: f.arn(app)})
	if apierror.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, apierror.Wrap(err, "read the tags of %s", naming.Function(app))
	}
	return true, nil
}

func (f *Functions) CreateRelease(ctx context.Context, p compute.Package) (string, error) {
	app := p.Build.App
	if err := f.logs.EnsureGroups(ctx, f.LogGroups(app), p.Tags); err != nil {
		return "", err
	}
	object, err := f.upload(ctx, p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.bucket.Delete(context.WithoutCancel(ctx), object) }()

	secret := ""
	if p.Edge != "" {
		secret = rand.Text()
	}
	version, err := f.publish(ctx, p, object, environment(p, secret))
	if err != nil {
		return "", err
	}
	err = f.checkHealth(ctx, app, version, secret)
	if err == nil && p.Edge != "" {
		err = f.openToEdge(ctx, p, version)
	}
	if err != nil {
		_ = f.deleteVersion(context.WithoutCancel(ctx), app, version)
		return "", err
	}
	return version, nil
}

func (f *Functions) upload(ctx context.Context, p compute.Package) (account.Object, error) {
	adapter, err := webAdapter()
	if err != nil {
		return account.Object{}, err
	}
	dir, err := os.MkdirTemp("", "ocel-upload-")
	if err != nil {
		return account.Object{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "function.zip")
	if err := p.Zip(path, maxMegabytes, adapter...); err != nil {
		return account.Object{}, err
	}
	return f.bucket.Upload(ctx, uploadPrefix(p.Build.App)+"function.zip", path)
}

func uploadPrefix(app provider.AppID) string { return naming.UploadPrefix(app) + "event/" }

func (f *Functions) publish(ctx context.Context, p compute.Package, object account.Object, env *types.Environment) (version string, err error) {
	ctx, end := progress.Start(ctx, "creating release")
	defer end(&err)
	name := naming.Function(p.Build.App)
	exists, err := f.Exists(ctx, p.Build.App)
	if err != nil {
		return "", err
	}
	if exists {
		version, err = f.update(ctx, name, p, object, env)
	} else {
		version, err = f.create(ctx, name, p, object, env)
	}
	if err != nil {
		return "", err
	}

	waiter := lambda.NewFunctionActiveV2Waiter(f.client, func(o *lambda.FunctionActiveV2WaiterOptions) {
		o.MinDelay, o.MaxDelay = compute.PollInterval, 4*compute.PollInterval
	})
	err = waiter.Wait(ctx, &lambda.GetFunctionInput{FunctionName: &name, Qualifier: &version}, settleTimeout)
	return version, apierror.Wrap(err, "wait for the release")
}

func (f *Functions) create(ctx context.Context, name string, p compute.Package, object account.Object, env *types.Environment) (version string, err error) {
	err = compute.RetryUntilRoleIsReady(ctx, func() error {
		created, err := f.client.CreateFunction(ctx, &lambda.CreateFunctionInput{
			FunctionName:  &name,
			Role:          &p.RoleARN,
			Runtime:       types.Runtime(p.Function.Runtime),
			Handler:       aws.String(compute.StartFile),
			Architectures: []types.Architecture{types.ArchitectureArm64},
			MemorySize:    aws.Int32(memoryMB),
			Timeout:       aws.Int32(int32(p.Timeout())),
			Environment:   env,
			Tags:          p.Tags,
			Publish:       true,
			Code:          &types.FunctionCode{S3Bucket: &f.bucket.Name, S3Key: &object.Key, S3ObjectVersion: &object.VersionID},
		})
		if err == nil {
			version = aws.ToString(created.Version)
		}
		return err
	})
	if err != nil {
		return "", apierror.Wrap(err, "create the function %s", name)
	}
	progress.ReportCreated(ctx, functionType, name)
	return version, nil
}

func (f *Functions) update(ctx context.Context, name string, p compute.Package, object account.Object, env *types.Environment) (version string, err error) {
	if _, err := f.client.TagResource(ctx, &lambda.TagResourceInput{Resource: f.arn(p.Build.App), Tags: p.Tags}); err != nil {
		return "", apierror.Wrap(err, "tag the function %s", name)
	}
	if err := f.awaitUpdated(ctx, name); err != nil {
		return "", err
	}
	_, err = f.client.UpdateFunctionConfiguration(ctx, &lambda.UpdateFunctionConfigurationInput{
		FunctionName: &name,
		Role:         &p.RoleARN,
		Runtime:      types.Runtime(p.Function.Runtime),
		Handler:      aws.String(compute.StartFile),
		MemorySize:   aws.Int32(memoryMB),
		Timeout:      aws.Int32(int32(p.Timeout())),
		Environment:  env,
	})
	if err != nil {
		return "", apierror.Wrap(err, "configure the function %s", name)
	}
	if err := f.awaitUpdated(ctx, name); err != nil {
		return "", err
	}
	updated, err := f.client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{
		FunctionName:    &name,
		Architectures:   []types.Architecture{types.ArchitectureArm64},
		Publish:         true,
		S3Bucket:        &f.bucket.Name,
		S3Key:           &object.Key,
		S3ObjectVersion: &object.VersionID,
	})
	if err != nil {
		return "", apierror.Wrap(err, "create a version of %s", name)
	}
	return aws.ToString(updated.Version), nil
}

func (f *Functions) awaitUpdated(ctx context.Context, name string) error {
	waiter := lambda.NewFunctionUpdatedV2Waiter(f.client, func(o *lambda.FunctionUpdatedV2WaiterOptions) {
		o.MinDelay, o.MaxDelay = compute.PollInterval, 4*compute.PollInterval
	})
	err := waiter.Wait(ctx, &lambda.GetFunctionInput{FunctionName: &name}, settleTimeout)
	return apierror.Wrap(err, "wait for the function %s", name)
}

func environment(p compute.Package, secret string) *types.Environment {
	variables := map[string]string{"AWS_LAMBDA_EXEC_WRAPPER": "/var/task/" + webAdapterPath, "NODE_ENV": "production"}
	maps.Copy(variables, p.Environment)
	if secret != "" {
		variables[secretVariable] = secret
	}
	return &types.Environment{Variables: variables}
}

func (f *Functions) Promote(ctx context.Context, app provider.AppID, version string) (string, error) {
	name := naming.Function(app)
	_, err := f.client.UpdateAlias(ctx, &lambda.UpdateAliasInput{FunctionName: &name, Name: aws.String(liveAlias), FunctionVersion: &version})
	if apierror.IsNotFound(err) {
		_, err = f.client.CreateAlias(ctx, &lambda.CreateAliasInput{FunctionName: &name, Name: aws.String(liveAlias), FunctionVersion: &version})
	}
	if err != nil {
		return "", apierror.Wrap(err, "point %s at the release", name)
	}

	found, err := f.client.GetFunctionUrlConfig(ctx, &lambda.GetFunctionUrlConfigInput{FunctionName: &name, Qualifier: aws.String(liveAlias)})
	if err != nil && !apierror.IsNotFound(err) {
		return "", apierror.Wrap(err, "read the URL of %s", name)
	}
	var url string
	if err == nil {
		url = strings.TrimSuffix(aws.ToString(found.FunctionUrl), "/")
	} else {
		if url, err = f.createURL(ctx, name, liveAlias); err != nil {
			return "", err
		}
		progress.ReportCreated(ctx, urlType, url)
	}
	return url, compute.AwaitSwitchover(ctx, url, switchoverTime, func(header http.Header) bool { return header.Get(compute.ReleaseHeader) == version })
}

func (f *Functions) createURL(ctx context.Context, name, alias string) (string, error) {
	for _, permission := range []*lambda.AddPermissionInput{
		{StatementId: aws.String("public-url"), Action: aws.String("lambda:InvokeFunctionUrl"), FunctionUrlAuthType: types.FunctionUrlAuthTypeNone},
		{StatementId: aws.String("public-invoke"), Action: aws.String("lambda:InvokeFunction"), InvokedViaFunctionUrl: aws.Bool(true)},
	} {
		permission.FunctionName, permission.Qualifier, permission.Principal = &name, &alias, aws.String("*")
		if _, err := f.client.AddPermission(ctx, permission); err != nil && !apierror.AlreadyExists(err) {
			return "", apierror.Wrap(err, "make %s public", name)
		}
	}
	created, err := f.client.CreateFunctionUrlConfig(ctx, &lambda.CreateFunctionUrlConfigInput{
		FunctionName: &name,
		Qualifier:    &alias,
		AuthType:     types.FunctionUrlAuthTypeNone,
		InvokeMode:   types.InvokeModeResponseStream,
	})
	if err != nil {
		return "", apierror.Wrap(err, "create a URL for %s", name)
	}
	return strings.TrimSuffix(aws.ToString(created.FunctionUrl), "/"), nil
}

func (f *Functions) DeleteOldReleases(ctx context.Context, app provider.AppID, keep int, behindEdge bool) error {
	name := naming.Function(app)
	versions, err := f.listVersions(ctx, name)
	if err != nil {
		return err
	}
	aliases, err := f.deleteOldAliases(ctx, name, keep, behindEdge)
	if err != nil {
		return err
	}
	isServed := func(version string) bool {
		return slices.ContainsFunc(aliases, func(alias types.AliasConfiguration) bool { return aws.ToString(alias.FunctionVersion) == version })
	}
	for _, version := range versions[min(keep, len(versions)):] {
		if isServed(version) {
			continue
		}
		if err := f.deleteVersion(ctx, app, version); err != nil {
			return err
		}
	}
	return nil
}

func (f *Functions) listVersions(ctx context.Context, name string) ([]string, error) {
	var versions []string
	pages := lambda.NewListVersionsByFunctionPaginator(f.client, &lambda.ListVersionsByFunctionInput{FunctionName: &name})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, apierror.Wrap(err, "list the versions of %s", name)
		}
		for _, found := range page.Versions {
			if version := aws.ToString(found.Version); version != latestVersion {
				versions = append(versions, version)
			}
		}
	}
	slices.SortFunc(versions, func(a, b string) int { return cmp.Compare(number(b), number(a)) })
	return versions, nil
}

func number(version string) int {
	n, _ := strconv.Atoi(version)
	return n
}

func (f *Functions) deleteVersion(ctx context.Context, app provider.AppID, version string) error {
	name := naming.Function(app)
	_, err := f.client.DeleteFunction(ctx, &lambda.DeleteFunctionInput{FunctionName: &name, Qualifier: &version})
	return apierror.Wrap(apierror.IgnoreNotFound(err), "delete version %s of %s", version, name)
}

func (f *Functions) ListResources(ctx context.Context, app provider.AppID) (resources []resource.Resource, err error) {
	exists, err := f.Exists(ctx, app)
	if err != nil {
		return nil, err
	}
	if exists {
		name := naming.Function(app)
		resources = append(resources, resource.New(functionType, name))
		live, err := f.client.GetFunctionUrlConfig(ctx, &lambda.GetFunctionUrlConfigInput{FunctionName: &name, Qualifier: aws.String(liveAlias)})
		if apierror.IgnoreNotFound(err) != nil {
			return nil, apierror.Wrap(err, "read the URL of %s", name)
		}
		if err == nil {
			resources = append(resources, resource.New(urlType, strings.TrimSuffix(aws.ToString(live.FunctionUrl), "/")))
		}
	}
	uploads, err := f.bucket.ListUploads(ctx, uploadPrefix(app))
	if err != nil {
		return nil, err
	}
	logs, err := f.logs.ListGroups(ctx, f.LogGroups(app))
	return slices.Concat(resources, uploads, logs), err
}

func (f *Functions) Delete(ctx context.Context, app provider.AppID) error {
	if err := f.deleteFunction(ctx, naming.Function(app)); err != nil {
		return err
	}
	if err := f.bucket.DeleteAll(ctx, uploadPrefix(app)); err != nil {
		return err
	}
	return f.logs.DeleteGroups(ctx, f.LogGroups(app))
}

func (f *Functions) deleteFunction(ctx context.Context, name string) error {
	live, err := f.client.GetFunctionUrlConfig(ctx, &lambda.GetFunctionUrlConfigInput{FunctionName: &name, Qualifier: aws.String(liveAlias)})
	if apierror.IgnoreNotFound(err) != nil {
		return apierror.Wrap(err, "read the URL of %s", name)
	}
	if err == nil {
		_, err := f.client.DeleteFunctionUrlConfig(ctx, &lambda.DeleteFunctionUrlConfigInput{FunctionName: &name, Qualifier: aws.String(liveAlias)})
		if apierror.IgnoreNotFound(err) != nil {
			return apierror.Wrap(err, "delete the URL of %s", name)
		}
		progress.ReportDeleted(ctx, urlType, strings.TrimSuffix(aws.ToString(live.FunctionUrl), "/"))
	}
	_, err = f.client.DeleteFunction(ctx, &lambda.DeleteFunctionInput{FunctionName: &name})
	if apierror.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return apierror.Wrap(err, "delete the function %s", name)
	}
	progress.ReportDeleted(ctx, functionType, name)
	return nil
}

func (f *Functions) arn(app provider.AppID) *string {
	return aws.String(f.account.ARN("lambda", "function:"+naming.Function(app)))
}
