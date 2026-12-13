package webfunction

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambdaweb"
	"github.com/aws/aws-sdk-go-v2/service/lambdaweb/types"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	functionType = "aws:lambda:WebFunction"
	endpointType = "aws:lambda:WebFunctionEndpoint"

	liveEndpoint     = "live"
	maxMegabytes     = 512
	requestTimeout   = 30
	settleTimeout    = 3 * time.Minute
	entrypointVar    = "AWS_LAMBDA_NODEJS_ENTRYPOINT"
	appLogGroup      = "/aws/lambda/web/%s"
	platformLogGroup = "/aws/lambda/web/%s.local"
)

var regions = []string{"us-east-1", "us-east-2", "us-west-2", "ap-northeast-1", "eu-west-1"}

func AvailableIn(region string) bool { return slices.Contains(regions, region) }

type Functions struct {
	account account.Account
	bucket  *account.Bucket
	client  *lambdaweb.Client
	logs    compute.Logs
}

var _ compute.Functions = (*Functions)(nil)

func New(a account.Account, bucket *account.Bucket) *Functions {
	return &Functions{account: a, bucket: bucket, client: lambdaweb.NewFromConfig(a.Config), logs: compute.NewLogs(a.Config)}
}

func (f *Functions) LogGroups(app provider.AppID) []string {
	name := naming.Function(app)
	return []string{fmt.Sprintf(appLogGroup, name), fmt.Sprintf(platformLogGroup, name)}
}

func (f *Functions) FindRepository(ctx context.Context, app provider.AppID) (string, bool, error) {
	if !AvailableIn(f.account.Region) {
		return "", false, nil
	}
	tags, err := f.client.ListTags(ctx, &lambdaweb.ListTagsInput{Resource: f.arn(app)})
	if apierror.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, apierror.Wrap(err, "read the tags of %s", naming.Function(app))
	}
	return tags.Tags[naming.RepositoryTag], true, nil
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

	revision, check, err := f.createRevision(ctx, p, f.revisionConfig(p, object))
	if revision == "" {
		_ = f.bucket.Delete(context.WithoutCancel(ctx), object)
		return "", err
	}
	if err == nil {
		err = f.checkHealth(ctx, app, revision, check)
	}
	if err != nil {
		_ = f.deleteRevision(context.WithoutCancel(ctx), app, revision)
		return "", err
	}
	return revision, nil
}

func (f *Functions) upload(ctx context.Context, p compute.Package) (account.Object, error) {
	dir, err := os.MkdirTemp("", "ocel-upload-")
	if err != nil {
		return account.Object{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "function.zip")
	if err := p.Zip(path, maxMegabytes); err != nil {
		return account.Object{}, err
	}
	return f.bucket.Upload(ctx, uploadPrefix(p.Build.App)+"function.zip", path)
}

func uploadPrefix(app provider.AppID) string { return naming.Function(app) + "/web/" }

func (f *Functions) revisionConfig(p compute.Package, object account.Object) *types.RevisionConfig {
	return &types.RevisionConfig{
		BuildConfig: &types.BuildConfig{
			CodeConfig:    &types.CodeConfig{S3Object: &types.S3Object{Bucket: &f.bucket.Name, Key: &object.Key, VersionId: &object.VersionID}},
			RuntimeConfig: &types.RuntimeConfig{Runtime: &p.Function.Runtime},
		},
		ServiceConfig: &types.ServiceConfig{
			ExecutionRoleArn:     &p.RoleARN,
			EnvironmentVariables: map[string]string{entrypointVar: compute.StartFile, "NODE_ENV": "production"},
			TimeoutSeconds:       aws.Int32(requestTimeout),
			TelemetryConfig:      &types.TelemetryConfig{LoggingConfig: &types.LoggingConfig{SystemLogLevel: types.SystemLogLevelWarn}},
		},
	}
}

func (f *Functions) createRevision(ctx context.Context, p compute.Package, config *types.RevisionConfig) (revision, checkEndpoint string, err error) {
	ctx, end := progress.Start(ctx, "creating release")
	defer end(&err)
	name := naming.Function(p.Build.App)
	checkEndpoint = newCheckEndpoint()
	_, exists, err := f.FindRepository(ctx, p.Build.App)
	if err != nil {
		return "", "", err
	}

	if !exists {
		err := compute.RetryUntilRoleIsReady(ctx, func() error {
			created, err := f.client.CreateWebFunction(ctx, &lambdaweb.CreateWebFunctionInput{
				FunctionName:   &name,
				RevisionConfig: config,
				Tags:           p.Tags,
				EndpointConfig: &types.EndpointConfig{EndpointName: &checkEndpoint, EndpointType: types.EndpointTypeHomeRegion, AuthType: types.AuthTypeIamAuth},
			})
			if err == nil {
				revision = aws.ToString(created.Revision.RevisionId)
			}
			return err
		})
		if err != nil {
			return "", "", apierror.Wrap(err, "create the web function %s", name)
		}
		progress.ReportCreated(ctx, functionType, name)
		return revision, checkEndpoint, f.awaitRevision(ctx, name, revision)
	}

	if _, err := f.client.TagResource(ctx, &lambdaweb.TagResourceInput{Resource: f.arn(p.Build.App), Tags: p.Tags}); err != nil {
		return "", "", apierror.Wrap(err, "tag the web function %s", name)
	}
	created, err := f.client.CreateWebFunctionRevision(ctx, &lambdaweb.CreateWebFunctionRevisionInput{
		FunctionName:  &name,
		BuildConfig:   config.BuildConfig,
		ServiceConfig: config.ServiceConfig,
	})
	if err != nil {
		return "", "", apierror.Wrap(err, "create a revision of %s", name)
	}
	revision = aws.ToString(created.RevisionId)
	if err := f.awaitRevision(ctx, name, revision); err != nil {
		return revision, "", err
	}
	return revision, checkEndpoint, f.createEndpoint(ctx, name, checkEndpoint, revision, types.AuthTypeIamAuth)
}

func (f *Functions) awaitRevision(ctx context.Context, name, revision string) error {
	waiter := lambdaweb.NewWebFunctionRevisionActiveWaiter(f.client, func(o *lambdaweb.WebFunctionRevisionActiveWaiterOptions) {
		o.MinDelay, o.MaxDelay = compute.PollInterval, 4*compute.PollInterval
	})
	err := waiter.Wait(ctx, &lambdaweb.GetWebFunctionRevisionInput{FunctionName: &name, RevisionId: &revision}, settleTimeout)
	if err == nil || ctx.Err() != nil {
		return err
	}
	found, getErr := f.client.GetWebFunctionRevision(ctx, &lambdaweb.GetWebFunctionRevisionInput{FunctionName: &name, RevisionId: &revision})
	if getErr == nil && found.State == types.RevisionStateFailed {
		return failure.New(failure.ReleaseRefused, "Lambda can't build the release: %s", aws.ToString(found.StateReason)).WithHint("the release didn't go live")
	}
	return apierror.Wrap(err, "wait for the release")
}

func (f *Functions) createEndpoint(ctx context.Context, name, endpoint, revision string, auth types.AuthType) error {
	_, err := f.client.CreateWebFunctionEndpoint(ctx, &lambdaweb.CreateWebFunctionEndpointInput{
		FunctionName:    &name,
		EndpointName:    &endpoint,
		EndpointType:    types.EndpointTypeHomeRegion,
		AuthType:        auth,
		RevisionWeights: allTrafficTo(revision),
	})
	return apierror.Wrap(err, "create the %s endpoint of %s", endpoint, name)
}

func (f *Functions) awaitEndpoint(ctx context.Context, name, endpoint string) (url string, err error) {
	waiter := lambdaweb.NewWebFunctionEndpointActiveWaiter(f.client, func(o *lambdaweb.WebFunctionEndpointActiveWaiterOptions) {
		o.MinDelay, o.MaxDelay = compute.PollInterval, 4*compute.PollInterval
	})
	found, err := waiter.WaitForOutput(ctx, &lambdaweb.GetWebFunctionEndpointInput{FunctionName: &name, EndpointName: &endpoint}, settleTimeout)
	if err != nil {
		return "", apierror.Wrap(err, "wait for the %s endpoint of %s", endpoint, name)
	}
	return "https://" + aws.ToString(found.DomainName), nil
}

func (f *Functions) Promote(ctx context.Context, app provider.AppID, revision string) (string, error) {
	name := naming.Function(app)
	_, err := f.client.GetWebFunctionEndpoint(ctx, &lambdaweb.GetWebFunctionEndpointInput{FunctionName: &name, EndpointName: aws.String(liveEndpoint)})
	firstTime := apierror.IsNotFound(err)
	switch {
	case firstTime:
		err = f.createEndpoint(ctx, name, liveEndpoint, revision, types.AuthTypeApplicationManaged)
	case err != nil:
		err = apierror.Wrap(err, "read the live endpoint of %s", name)
	default:
		err = f.moveLiveEndpoint(ctx, name, revision)
	}
	if err != nil {
		return "", err
	}

	url, err := f.awaitEndpoint(ctx, name, liveEndpoint)
	if err != nil {
		return "", err
	}
	if firstTime {
		progress.ReportCreated(ctx, endpointType, url)
	}
	return url, compute.AwaitSwitchover(ctx, url, func(header http.Header) bool {
		return strings.Contains(header.Get(logStreamHeader), "["+revision+"]")
	})
}

func (f *Functions) moveLiveEndpoint(ctx context.Context, name, revision string) error {
	_, err := f.client.UpdateWebFunctionEndpoint(ctx, &lambdaweb.UpdateWebFunctionEndpointInput{
		FunctionName:    &name,
		EndpointName:    aws.String(liveEndpoint),
		RevisionWeights: allTrafficTo(revision),
	})
	if err != nil {
		return apierror.Wrap(err, "point %s at the release", name)
	}
	waiter := lambdaweb.NewWebFunctionEndpointUpdatedWaiter(f.client, func(o *lambdaweb.WebFunctionEndpointUpdatedWaiterOptions) {
		o.MinDelay, o.MaxDelay = compute.PollInterval, 4*compute.PollInterval
	})
	err = waiter.Wait(ctx, &lambdaweb.GetWebFunctionEndpointInput{FunctionName: &name, EndpointName: aws.String(liveEndpoint)}, settleTimeout)
	return apierror.Wrap(err, "wait for %s to serve the release", name)
}

func (f *Functions) DeleteOldReleases(ctx context.Context, app provider.AppID, keep int) error {
	name := naming.Function(app)
	revisions, err := f.listRevisions(ctx, name)
	if err != nil {
		return err
	}
	live, err := f.client.GetWebFunctionEndpoint(ctx, &lambdaweb.GetWebFunctionEndpointInput{FunctionName: &name, EndpointName: aws.String(liveEndpoint)})
	if err != nil {
		return apierror.Wrap(err, "read the live endpoint of %s", name)
	}

	for _, revision := range revisions[min(keep, len(revisions)):] {
		id := aws.ToString(revision.RevisionId)
		if slices.ContainsFunc(live.RevisionWeights, func(w types.RevisionWeight) bool { return aws.ToString(w.RevisionId) == id }) {
			continue
		}
		if err := f.deleteRevision(ctx, app, id); err != nil {
			return err
		}
	}
	return nil
}

func (f *Functions) listRevisions(ctx context.Context, name string) ([]types.FunctionRevisionSummary, error) {
	var revisions []types.FunctionRevisionSummary
	pages := lambdaweb.NewListWebFunctionRevisionsPaginator(f.client, &lambdaweb.ListWebFunctionRevisionsInput{FunctionName: &name})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, apierror.Wrap(err, "list the revisions of %s", name)
		}
		revisions = append(revisions, page.Revisions...)
	}
	slices.SortFunc(revisions, func(a, b types.FunctionRevisionSummary) int {
		return cmp.Or(aws.ToTime(b.CreatedAt).Compare(aws.ToTime(a.CreatedAt)), strings.Compare(aws.ToString(a.RevisionId), aws.ToString(b.RevisionId)))
	})
	return revisions, nil
}

func (f *Functions) deleteRevision(ctx context.Context, app provider.AppID, revision string) error {
	name := naming.Function(app)
	found, err := f.client.GetWebFunctionRevision(ctx, &lambdaweb.GetWebFunctionRevisionInput{FunctionName: &name, RevisionId: &revision})
	if apierror.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return apierror.Wrap(err, "read revision %s of %s", revision, name)
	}
	_, err = f.client.DeleteWebFunctionRevision(ctx, &lambdaweb.DeleteWebFunctionRevisionInput{FunctionName: &name, RevisionId: &revision})
	if apierror.IgnoreNotFound(err) != nil {
		return apierror.Wrap(err, "delete revision %s of %s", revision, name)
	}
	if found.BuildConfig == nil || found.BuildConfig.CodeConfig == nil || found.BuildConfig.CodeConfig.S3Object == nil {
		return nil
	}
	object := found.BuildConfig.CodeConfig.S3Object
	return f.bucket.Delete(ctx, account.Object{Key: aws.ToString(object.Key), VersionID: aws.ToString(object.VersionId)})
}

func (f *Functions) ListResources(ctx context.Context, app provider.AppID) (resources []resource.Resource, err error) {
	_, exists, err := f.FindRepository(ctx, app)
	if err != nil {
		return nil, err
	}
	if exists {
		name := naming.Function(app)
		resources = append(resources, resource.New(functionType, name))
		live, err := f.client.GetWebFunctionEndpoint(ctx, &lambdaweb.GetWebFunctionEndpointInput{FunctionName: &name, EndpointName: aws.String(liveEndpoint)})
		if apierror.IgnoreNotFound(err) != nil {
			return nil, apierror.Wrap(err, "read the live endpoint of %s", name)
		}
		if err == nil {
			resources = append(resources, resource.New(endpointType, "https://"+aws.ToString(live.DomainName)))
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
	_, exists, err := f.FindRepository(ctx, app)
	if err != nil {
		return err
	}
	if exists {
		if err := f.deleteFunction(ctx, naming.Function(app)); err != nil {
			return err
		}
	}
	if err := f.bucket.DeleteAll(ctx, uploadPrefix(app)); err != nil {
		return err
	}
	return f.logs.DeleteGroups(ctx, f.LogGroups(app))
}

func (f *Functions) deleteFunction(ctx context.Context, name string) (err error) {
	ctx, end := progress.Start(ctx, "deleting function")
	defer end(&err)
	endpoints, err := f.listEndpoints(ctx, name)
	if err != nil {
		return err
	}
	for _, endpoint := range endpoints {
		if err := f.deleteEndpoint(ctx, name, aws.ToString(endpoint.EndpointName)); err != nil {
			return err
		}
	}
	for _, endpoint := range endpoints {
		if err := f.awaitEndpointDeleted(ctx, name, aws.ToString(endpoint.EndpointName)); err != nil {
			return err
		}
		if aws.ToString(endpoint.EndpointName) == liveEndpoint {
			progress.ReportDeleted(ctx, endpointType, "https://"+aws.ToString(endpoint.DomainName))
		}
	}

	if _, err := f.client.DeleteWebFunction(ctx, &lambdaweb.DeleteWebFunctionInput{FunctionName: &name}); apierror.IgnoreNotFound(err) != nil {
		return apierror.Wrap(err, "delete the web function %s", name)
	}
	waiter := lambdaweb.NewWebFunctionDeletedWaiter(f.client, func(o *lambdaweb.WebFunctionDeletedWaiterOptions) {
		o.MinDelay, o.MaxDelay = compute.PollInterval, 4*compute.PollInterval
	})
	err = waiter.Wait(ctx, &lambdaweb.GetWebFunctionInput{FunctionName: &name}, settleTimeout)
	if err != nil {
		return apierror.Wrap(err, "wait for %s to be deleted", name)
	}
	progress.ReportDeleted(ctx, functionType, name)
	return nil
}

func (f *Functions) listEndpoints(ctx context.Context, name string) ([]types.FunctionEndpointSummary, error) {
	var endpoints []types.FunctionEndpointSummary
	pages := lambdaweb.NewListWebFunctionEndpointsPaginator(f.client, &lambdaweb.ListWebFunctionEndpointsInput{FunctionName: &name})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, apierror.Wrap(err, "list the endpoints of %s", name)
		}
		endpoints = append(endpoints, page.Endpoints...)
	}
	return endpoints, nil
}

func (f *Functions) deleteEndpoint(ctx context.Context, name, endpoint string) error {
	_, err := f.client.DeleteWebFunctionEndpoint(ctx, &lambdaweb.DeleteWebFunctionEndpointInput{FunctionName: &name, EndpointName: &endpoint})
	return apierror.Wrap(apierror.IgnoreNotFound(err), "delete the %s endpoint of %s", endpoint, name)
}

func (f *Functions) awaitEndpointDeleted(ctx context.Context, name, endpoint string) error {
	waiter := lambdaweb.NewWebFunctionEndpointDeletedWaiter(f.client, func(o *lambdaweb.WebFunctionEndpointDeletedWaiterOptions) {
		o.MinDelay, o.MaxDelay = compute.PollInterval, 4*compute.PollInterval
	})
	err := waiter.Wait(ctx, &lambdaweb.GetWebFunctionEndpointInput{FunctionName: &name, EndpointName: &endpoint}, settleTimeout)
	return apierror.Wrap(err, "wait for the %s endpoint of %s to be deleted", endpoint, name)
}

func (f *Functions) arn(app provider.AppID) *string {
	return aws.String(f.account.ARN("lambda", "web-function/"+naming.Function(app)))
}

func allTrafficTo(revision string) []types.RevisionWeight {
	return []types.RevisionWeight{{RevisionId: &revision, Weight: aws.Int32(100)}}
}
