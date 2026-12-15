package webfunction

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambdaweb"
	"github.com/aws/aws-sdk-go-v2/service/lambdaweb/types"

	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/iampolicy"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

func (f *Functions) EdgeReleases(ctx context.Context, app provider.AppID) (map[string]compute.EdgeRelease, error) {
	endpoints, err := f.listEndpoints(ctx, naming.Function(app))
	if err != nil {
		return nil, err
	}
	releases := map[string]compute.EdgeRelease{}
	newest, _ := splitReleases(endpoints, compute.MostEdgeReleases)
	for _, endpoint := range newest {
		releases[aws.ToString(endpoint.EndpointName)] = compute.EdgeRelease{Host: aws.ToString(endpoint.DomainName), Open: endpoint.AuthType == types.AuthTypeApplicationManaged}
	}
	return releases, nil
}

func (f *Functions) allowCloudFront(ctx context.Context, app provider.AppID, distribution string) error {
	policy, err := iampolicy.Write(iampolicy.Statement{
		Principal: iampolicy.Service("cloudfront.amazonaws.com"),
		Action:    []string{"lambda:InvokeWebFunctionEndpoint"},
		Resource:  []string{aws.ToString(f.arn(app)) + "/endpoint/*"},
		Condition: iampolicy.Condition{"StringEquals": {"aws:SourceArn": distribution}},
	})
	if err != nil {
		return err
	}
	_, err = f.client.PutResourcePolicy(ctx, &lambdaweb.PutResourcePolicyInput{ResourceArn: f.arn(app), Policy: &policy})
	return apierror.Wrap(err, "let CloudFront reach %s", naming.Function(app))
}

func (f *Functions) makeRoomForEndpoint(ctx context.Context, app provider.AppID) error {
	exists, err := f.Exists(ctx, app)
	if err != nil || !exists {
		return err
	}
	name := naming.Function(app)
	endpoints, err := f.listEndpoints(ctx, name)
	if err != nil {
		return err
	}
	_, old := splitReleases(endpoints, compute.MostEdgeReleases)
	return f.deleteEndpoints(ctx, name, old)
}

func (f *Functions) deleteOldEndpoints(ctx context.Context, name string, keep int, behindEdge bool) (kept []types.FunctionEndpointSummary, err error) {
	endpoints, err := f.listEndpoints(ctx, name)
	if err != nil {
		return nil, err
	}
	_, old := splitReleases(endpoints, 0)
	if behindEdge {
		_, old = splitReleases(endpoints, min(keep, compute.MostEdgeReleases))
		for _, endpoint := range endpoints {
			if aws.ToString(endpoint.EndpointName) == liveEndpoint {
				old = append(old, endpoint)
			}
		}
	}
	kept = slices.DeleteFunc(endpoints, func(endpoint types.FunctionEndpointSummary) bool {
		return slices.ContainsFunc(old, func(one types.FunctionEndpointSummary) bool {
			return aws.ToString(one.EndpointName) == aws.ToString(endpoint.EndpointName)
		})
	})
	return kept, f.deleteEndpoints(ctx, name, old)
}

func (f *Functions) deleteEndpoints(ctx context.Context, name string, endpoints []types.FunctionEndpointSummary) error {
	for _, endpoint := range endpoints {
		if err := f.deleteEndpoint(ctx, name, aws.ToString(endpoint.EndpointName)); err != nil {
			return err
		}
	}
	for _, endpoint := range endpoints {
		if err := f.awaitEndpointDeleted(ctx, name, aws.ToString(endpoint.EndpointName)); err != nil {
			return err
		}
	}
	return nil
}

func splitReleases(endpoints []types.FunctionEndpointSummary, keep int) (newest, old []types.FunctionEndpointSummary) {
	var releases []types.FunctionEndpointSummary
	for _, endpoint := range endpoints {
		name := aws.ToString(endpoint.EndpointName)
		if name != liveEndpoint && !strings.HasPrefix(name, checkEndpointPrefix) {
			releases = append(releases, endpoint)
		}
	}
	slices.SortFunc(releases, func(a, b types.FunctionEndpointSummary) int {
		return cmp.Compare(aws.ToString(b.EndpointName), aws.ToString(a.EndpointName))
	})
	keep = min(keep, len(releases))
	return releases[:keep], releases[keep:]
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
