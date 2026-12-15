package cloudfront

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	mostFunctionBytes = 10 << 10
	mostComputeUsed   = 70
	mostPathsTested   = 3
)

//go:embed function.js
var functionSource string

type routes struct {
	Name           string                         `json:"name"`
	Live           string                         `json:"live"`
	Releases       map[string]compute.EdgeRelease `json:"releases"`
	Timeout        int                            `json:"timeout"`
	Immutable      []string                       `json:"immutable"`
	Shared         string                         `json:"shared"`
	Never          []buildoutput.Rule             `json:"never"`
	VaryBy         []string                       `json:"varyBy"`
	AlsoVary       []buildoutput.RequestParts     `json:"alsoVary"`
	PrivateCookies []string                       `json:"privateCookies"`
	Ask            buildoutput.ReleaseParameters  `json:"ask"`
	Address        string                         `json:"address"`
	Redirect       []string                       `json:"redirect"`
}

const matchesNothing = "(?!)"

func routesOf(release Release) routes {
	address, redirect := "", []string{}
	if len(release.Domains) > 0 {
		address, redirect = release.Domains[0], release.Domains[1:]
	}
	return routes{
		Address:        address,
		Redirect:       redirect,
		Live:           release.ID,
		Releases:       release.Releases,
		Timeout:        min(release.Timeout, longestSilence),
		Immutable:      orEmpty(release.Edge.Immutable),
		Shared:         pathPattern(release.Edge.Shared),
		Never:          mergeUnconditional(release.Edge.Never),
		VaryBy:         orEmpty(release.Edge.VaryBy),
		AlsoVary:       orEmpty(release.Edge.AlsoVary),
		PrivateCookies: orEmpty(release.Edge.PrivateCookies),
		Ask:            release.Edge.Release,
	}
}

func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

func (r routes) withoutShared() routes {
	r.Shared, r.Never = matchesNothing, []buildoutput.Rule{}
	return r
}

func pathPattern(paths []string) string {
	if len(paths) == 0 {
		return matchesNothing
	}
	var patterns []string
	for _, path := range paths {
		pattern := regexp.QuoteMeta(strings.TrimSuffix(path, "/"))
		pattern = strings.ReplaceAll(pattern, `\*\*`, ".+")
		patterns = append(patterns, strings.ReplaceAll(pattern, `\*`, "[^/]+"))
	}
	return "^(?:" + strings.Join(patterns, "|") + ")/?$"
}

func mergeUnconditional(rules []buildoutput.Rule) []buildoutput.Rule {
	merged := []buildoutput.Rule{}
	var paths []string
	for _, rule := range rules {
		if len(rule.Has)+len(rule.Missing) > 0 {
			merged = append(merged, rule)
		} else {
			paths = append(paths, "(?:"+rule.Path+")")
		}
	}
	if len(paths) > 0 {
		merged = append(merged, buildoutput.Rule{Path: strings.Join(paths, "|")})
	}
	return merged
}

func (r routes) function() ([]byte, error) {
	var app bytes.Buffer
	encoder := json.NewEncoder(&app)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(r); err != nil {
		return nil, err
	}
	var lines []string
	for line := range strings.Lines(functionSource) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return []byte(strings.Replace(strings.Join(lines, "\n"), "__APP__", strings.TrimSpace(app.String()), 1)), nil
}

func (e *Edges) ensureFunction(ctx context.Context, app provider.AppID) (arn string, err error) {
	name := naming.Edge(app, e.account.Region)
	initial := routesOf(Release{})
	initial.Name = name
	code, err := initial.function()
	if err != nil {
		return "", err
	}
	created, err := e.client.CreateFunction(ctx, &cloudfront.CreateFunctionInput{
		Name:           &name,
		FunctionConfig: &types.FunctionConfig{Comment: aws.String(""), Runtime: types.FunctionRuntimeCloudfrontJs20},
		FunctionCode:   code,
	})
	if err == nil {
		progress.ReportCreated(ctx, functionType, name)
		return aws.ToString(created.FunctionSummary.FunctionMetadata.FunctionARN), e.makeLive(ctx, name, created.ETag)
	}
	if !apierror.AlreadyExists(err) {
		return "", apierror.Wrap(err, "create the CloudFront function %s", name)
	}
	found, err := e.describeFunction(ctx, name)
	if err != nil {
		return "", err
	}
	return aws.ToString(found.FunctionSummary.FunctionMetadata.FunctionARN), e.makeLive(ctx, name, found.ETag)
}

func (e *Edges) publish(ctx context.Context, name string, release Release) error {
	paths := []string{"/a/page/nobody/has"}
	for _, shared := range release.Edge.Shared {
		paths = append(paths, strings.ReplaceAll(shared, "*", "a"))
	}
	paths = paths[max(0, len(paths)-mostPathsTested):]
	r := routesOf(release)
	r.Name = name
	found, err := e.describeFunction(ctx, name)
	if err != nil {
		return err
	}
	version, config := found.ETag, found.FunctionSummary.FunctionConfig
	for _, candidate := range []routes{r, r.withoutShared()} {
		code, err := candidate.function()
		if err != nil {
			return err
		}
		if len(code) > mostFunctionBytes {
			continue
		}
		updated, err := e.client.UpdateFunction(ctx, &cloudfront.UpdateFunctionInput{Name: &name, IfMatch: version, FunctionConfig: config, FunctionCode: code})
		if err != nil {
			return apierror.Wrap(err, "update the CloudFront function %s", name)
		}
		version = updated.ETag
		isFastEnough, err := e.test(ctx, name, version, paths)
		if err != nil {
			return err
		}
		if isFastEnough {
			return e.makeLive(ctx, name, version)
		}
	}
	return fmt.Errorf("the CloudFront function %s is too large or too slow for CloudFront", name)
}

func (e *Edges) test(ctx context.Context, name string, version *string, paths []string) (isFastEnough bool, err error) {
	slowest := 0
	for _, uri := range paths {
		event := fmt.Sprintf(`{"version":"1.0","context":{"eventType":"viewer-request","requestId":"ocel"},"viewer":{"ip":"192.0.2.1"},"request":{"method":"GET","uri":%q,"querystring":{},"cookies":{},"headers":{"host":{"value":"example.com"}}}}`, uri)
		tested, err := e.client.TestFunction(ctx, &cloudfront.TestFunctionInput{Name: &name, IfMatch: version, EventObject: []byte(event), Stage: types.FunctionStageDevelopment})
		if err != nil {
			return false, apierror.Wrap(err, "test the CloudFront function %s", name)
		}
		if message := aws.ToString(tested.TestResult.FunctionErrorMessage); message != "" {
			return false, fmt.Errorf("the CloudFront function %s fails: %s", name, message)
		}
		used, err := strconv.Atoi(aws.ToString(tested.TestResult.ComputeUtilization))
		if err != nil {
			return false, fmt.Errorf("read how long the CloudFront function %s ran: %w", name, err)
		}
		slowest = max(slowest, used)
	}
	return slowest <= mostComputeUsed, nil
}

func (e *Edges) describeFunction(ctx context.Context, name string) (*cloudfront.DescribeFunctionOutput, error) {
	found, err := e.client.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{Name: &name, Stage: types.FunctionStageDevelopment})
	return found, apierror.Wrap(err, "read the CloudFront function %s", name)
}

func (e *Edges) makeLive(ctx context.Context, name string, version *string) error {
	_, err := e.client.PublishFunction(ctx, &cloudfront.PublishFunctionInput{Name: &name, IfMatch: version})
	return apierror.Wrap(err, "publish the CloudFront function %s", name)
}

func (e *Edges) deleteFunction(ctx context.Context, name string) error {
	found, err := e.client.DescribeFunction(ctx, &cloudfront.DescribeFunctionInput{Name: &name, Stage: types.FunctionStageDevelopment})
	if apierror.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return apierror.Wrap(err, "read the CloudFront function %s", name)
	}
	if _, err := e.client.DeleteFunction(ctx, &cloudfront.DeleteFunctionInput{Name: &name, IfMatch: found.ETag}); err != nil {
		return apierror.Wrap(err, "delete the CloudFront function %s", name)
	}
	progress.ReportDeleted(ctx, functionType, name)
	return nil
}
