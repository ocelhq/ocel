package cloudfront

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/pkg/tracing"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	distributionType = "aws:cloudfront:Distribution"
	functionType     = "aws:cloudfront:Function"

	deployTimeout  = 20 * time.Minute
	switchoverTime = time.Minute
	longestSilence = 120
)

type Edges struct {
	account account.Account
	bucket  *account.Bucket
	client  *cloudfront.Client
}

type Distribution struct {
	ID  string
	ARN string
	URL string
}

func (d Distribution) Domain() string { return strings.TrimPrefix(d.URL, "https://") }

type Release struct {
	ID       string
	Releases map[string]compute.EdgeRelease
	Timeout  int
	Edge     buildoutput.Edge
	Domains  []string
}

func New(a account.Account, bucket *account.Bucket) *Edges {
	return &Edges{account: a, bucket: bucket, client: cloudfront.NewFromConfig(a.Config)}
}

func (e *Edges) Find(ctx context.Context, app provider.AppID) (_ Distribution, found bool, err error) {
	name := naming.Edge(app, e.account.Region)
	pages := cloudfront.NewListDistributionsPaginator(e.client, &cloudfront.ListDistributionsInput{})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return Distribution{}, false, apierror.Wrap(err, "list the CloudFront distributions")
		}
		for _, listed := range page.DistributionList.Items {
			if aws.ToString(listed.Comment) == name {
				return Distribution{ID: aws.ToString(listed.Id), ARN: aws.ToString(listed.ARN), URL: "https://" + aws.ToString(listed.DomainName)}, true, nil
			}
		}
	}
	return Distribution{}, false, nil
}

func (e *Edges) Ensure(ctx context.Context, app provider.AppID, tags map[string]string) (_ Distribution, err error) {
	ctx, end := progress.Start(ctx, "preparing CloudFront")
	defer end(&err)
	if err := e.bucket.Ensure(ctx); err != nil {
		return Distribution{}, err
	}
	if distribution, found, err := e.Find(ctx, app); err != nil || found {
		if err == nil {
			err = e.update(ctx, distribution, tags)
		}
		return distribution, err
	}
	return e.create(ctx, app, tags)
}

func (e *Edges) update(ctx context.Context, distribution Distribution, tags map[string]string) error {
	if _, err := e.client.TagResource(ctx, &cloudfront.TagResourceInput{Resource: &distribution.ARN, Tags: tagsOf(tags)}); err != nil {
		return apierror.Wrap(err, "tag the distribution %s", distribution.ID)
	}
	return e.setEnabled(ctx, distribution.ID, true)
}

func (e *Edges) create(ctx context.Context, app provider.AppID, tags map[string]string) (Distribution, error) {
	cachePolicy, err := e.ensureCachePolicy(ctx)
	if err != nil {
		return Distribution{}, err
	}
	fileAccess, err := e.ensureFileAccess(ctx)
	if err != nil {
		return Distribution{}, err
	}
	function, err := e.ensureFunction(ctx, app)
	if err != nil {
		return Distribution{}, err
	}
	created, err := e.client.CreateDistributionWithTags(ctx, &cloudfront.CreateDistributionWithTagsInput{DistributionConfigWithTags: &types.DistributionConfigWithTags{
		DistributionConfig: e.distribution(app, cachePolicy, fileAccess, function),
		Tags:               tagsOf(tags),
	}})
	if err != nil {
		return Distribution{}, apierror.Wrap(err, "create the CloudFront distribution of %s", app)
	}
	distribution := Distribution{
		ID:  aws.ToString(created.Distribution.Id),
		ARN: aws.ToString(created.Distribution.ARN),
		URL: "https://" + aws.ToString(created.Distribution.DomainName),
	}
	progress.ReportCreated(ctx, distributionType, distribution.ID)
	return distribution, nil
}

func (e *Edges) Promote(ctx context.Context, app provider.AppID, distribution Distribution, release Release) error {
	if err := e.awaitDeployed(ctx, distribution.ID); err != nil {
		return err
	}
	if err := e.publish(ctx, naming.Edge(app, e.account.Region), release); err != nil {
		return err
	}
	return awaitRelease(ctx, distribution.URL, release.ID, switchoverTime)
}

func awaitRelease(ctx context.Context, url, id string, timeout time.Duration) (err error) {
	ctx, end := progress.Start(ctx, "switching over")
	defer end(&err)
	wait, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err = compute.AwaitRelease(wait, url, func(header http.Header) bool {
		return header.Get(compute.ReleaseHeader) == id
	})
	if err == nil {
		err = awaitRoute(wait, url)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return failure.New(failure.PlatformUnavailable, "CloudFront didn't serve the new release at %s within %s", url, timeout).WithHint("try again in a minute").WithCause(err)
	}
	return nil
}

func awaitRoute(ctx context.Context, url string) error {
	previousReady := false
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodHead, url+"/", nil)
		if err != nil {
			return err
		}
		request.Close = true
		response, err := tracing.RoundTrip(request)
		ready := err == nil && response.StatusCode < http.StatusInternalServerError
		if err == nil {
			response.Body.Close()
		}
		if ready && previousReady {
			return nil
		}
		previousReady = ready
		if err := compute.Sleep(ctx, compute.PollInterval); err != nil {
			return err
		}
	}
}

func (e *Edges) awaitDeployed(ctx context.Context, id string) (err error) {
	found, err := e.client.GetDistribution(ctx, &cloudfront.GetDistributionInput{Id: &id})
	if err != nil {
		return apierror.Wrap(err, "read the distribution %s", id)
	}
	if aws.ToString(found.Distribution.Status) == "Deployed" {
		return nil
	}
	ctx, end := progress.Start(ctx, "waiting for CloudFront")
	defer end(&err)
	waiter := cloudfront.NewDistributionDeployedWaiter(e.client, func(o *cloudfront.DistributionDeployedWaiterOptions) {
		o.MinDelay, o.MaxDelay = 5*time.Second, 10*time.Second
	})
	return apierror.Wrap(waiter.Wait(ctx, &cloudfront.GetDistributionInput{Id: &id}, deployTimeout), "wait for the distribution %s", id)
}

func (e *Edges) setEnabled(ctx context.Context, id string, enabled bool) error {
	found, err := e.client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: &id})
	if err != nil {
		return apierror.Wrap(err, "read the distribution %s", id)
	}
	config := found.DistributionConfig
	if aws.ToBool(config.Enabled) == enabled {
		return nil
	}
	config.Enabled = &enabled
	_, err = e.client.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{Id: &id, IfMatch: found.ETag, DistributionConfig: config})
	return apierror.Wrap(err, "update the distribution %s", id)
}

func (e *Edges) ListResources(ctx context.Context, app provider.AppID) ([]resource.Resource, error) {
	var resources []resource.Resource
	distribution, found, err := e.Find(ctx, app)
	if err != nil {
		return nil, err
	}
	if found {
		resources = append(resources, resource.New(distributionType, distribution.ID))
	}
	name := naming.Edge(app, e.account.Region)
	_, err = e.client.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{Name: &name})
	if apierror.IsNotFound(err) {
		return resources, nil
	}
	if err != nil {
		return nil, apierror.Wrap(err, "read the CloudFront function %s", name)
	}
	return append(resources, resource.New(functionType, name)), nil
}

func (e *Edges) Delete(ctx context.Context, app provider.AppID) error {
	distribution, found, err := e.Find(ctx, app)
	if err != nil {
		return err
	}
	if found {
		if err := e.deleteDistribution(ctx, distribution.ID); err != nil {
			return err
		}
	}
	return e.deleteFunction(ctx, naming.Edge(app, e.account.Region))
}

func (e *Edges) deleteDistribution(ctx context.Context, id string) (err error) {
	ctx, end := progress.Start(ctx, "deleting distribution")
	defer end(&err)
	if err := e.setEnabled(ctx, id, false); err != nil {
		return err
	}
	if err := e.awaitDeployed(ctx, id); err != nil {
		return err
	}
	found, err := e.client.GetDistribution(ctx, &cloudfront.GetDistributionInput{Id: &id})
	if err != nil {
		return apierror.Wrap(err, "read the distribution %s", id)
	}
	if _, err := e.client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: &id, IfMatch: found.ETag}); err != nil {
		return apierror.Wrap(err, "delete the distribution %s", id)
	}
	progress.ReportDeleted(ctx, distributionType, id)
	return nil
}
