package cloudfront

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	cachePolicyName = "ocel-by-key"
	fileAccessName  = "ocel-files"
	keyHeader       = "x-ocel-key"
	tagHeader       = "cache-tag"
	filesOrigin     = "files"
	oneYear         = 365 * 24 * 60 * 60

	allViewerExceptHostHeader = "b689b0a8-53d0-40ab-baf2-68738e2966ac"
)

var (
	everyMethod = []types.Method{"GET", "HEAD", "OPTIONS", "PUT", "POST", "PATCH", "DELETE"}
	readMethods = []types.Method{"GET", "HEAD"}
	errorCodes  = []int32{400, 403, 404, 405, 414, 416, 500, 501, 502, 503, 504}
)

func (e *Edges) distribution(app provider.AppID, cachePolicy, fileAccess, function string) *types.DistributionConfig {
	name := naming.Edge(app, e.account.Region)
	var errors []types.CustomErrorResponse
	for _, code := range errorCodes {
		errors = append(errors, types.CustomErrorResponse{ErrorCode: aws.Int32(code), ErrorCachingMinTTL: aws.Int64(0)})
	}
	return &types.DistributionConfig{
		CallerReference: aws.String(name + "-" + fmt.Sprint(time.Now().UnixMilli())),
		Comment:         &name,
		Enabled:         aws.Bool(true),
		HttpVersion:     types.HttpVersionHttp2and3,
		IsIPV6Enabled:   aws.Bool(true),
		CacheTagConfig:  &types.CacheTagConfig{HeaderName: aws.String(tagHeader)},
		Origins: &types.Origins{Quantity: aws.Int32(1), Items: []types.Origin{{
			Id:                    aws.String(filesOrigin),
			DomainName:            aws.String(e.bucket.Domain()),
			OriginPath:            aws.String("/" + strings.TrimSuffix(naming.ReleasesPrefix(app), "/")),
			OriginAccessControlId: &fileAccess,
			S3OriginConfig:        &types.S3OriginConfig{OriginAccessIdentity: aws.String("")},
		}}},
		DefaultCacheBehavior: &types.DefaultCacheBehavior{
			TargetOriginId:        aws.String(filesOrigin),
			ViewerProtocolPolicy:  types.ViewerProtocolPolicyRedirectToHttps,
			Compress:              aws.Bool(true),
			CachePolicyId:         &cachePolicy,
			OriginRequestPolicyId: aws.String(allViewerExceptHostHeader),
			AllowedMethods: &types.AllowedMethods{
				Quantity:      aws.Int32(int32(len(everyMethod))),
				Items:         everyMethod,
				CachedMethods: &types.CachedMethods{Quantity: aws.Int32(int32(len(readMethods))), Items: readMethods},
			},
			FunctionAssociations: &types.FunctionAssociations{Quantity: aws.Int32(1), Items: []types.FunctionAssociation{
				{EventType: types.EventTypeViewerRequest, FunctionARN: &function},
			}},
		},
		CustomErrorResponses: &types.CustomErrorResponses{Quantity: aws.Int32(int32(len(errors))), Items: errors},
	}
}

func (e *Edges) ensureCachePolicy(ctx context.Context) (id string, err error) {
	created, err := e.client.CreateCachePolicy(ctx, &cloudfront.CreateCachePolicyInput{CachePolicyConfig: &types.CachePolicyConfig{
		Name:       aws.String(cachePolicyName),
		MinTTL:     aws.Int64(0),
		DefaultTTL: aws.Int64(0),
		MaxTTL:     aws.Int64(oneYear),
		ParametersInCacheKeyAndForwardedToOrigin: &types.ParametersInCacheKeyAndForwardedToOrigin{
			EnableAcceptEncodingBrotli: aws.Bool(true),
			EnableAcceptEncodingGzip:   aws.Bool(true),
			CookiesConfig:              &types.CachePolicyCookiesConfig{CookieBehavior: types.CachePolicyCookieBehaviorNone},
			QueryStringsConfig:         &types.CachePolicyQueryStringsConfig{QueryStringBehavior: types.CachePolicyQueryStringBehaviorNone},
			HeadersConfig: &types.CachePolicyHeadersConfig{
				HeaderBehavior: types.CachePolicyHeaderBehaviorWhitelist,
				Headers:        &types.Headers{Quantity: aws.Int32(1), Items: []string{keyHeader}},
			},
		},
	}})
	if err == nil {
		return aws.ToString(created.CachePolicy.Id), nil
	}
	if !apierror.AlreadyExists(err) {
		return "", apierror.Wrap(err, "create the CloudFront cache policy %s", cachePolicyName)
	}
	for input := (&cloudfront.ListCachePoliciesInput{Type: types.CachePolicyTypeCustom}); ; {
		listed, err := e.client.ListCachePolicies(ctx, input)
		if err != nil {
			return "", apierror.Wrap(err, "list the CloudFront cache policies")
		}
		for _, found := range listed.CachePolicyList.Items {
			if aws.ToString(found.CachePolicy.CachePolicyConfig.Name) == cachePolicyName {
				return aws.ToString(found.CachePolicy.Id), nil
			}
		}
		if input.Marker = listed.CachePolicyList.NextMarker; aws.ToString(input.Marker) == "" {
			return "", fmt.Errorf("CloudFront has the cache policy %s but doesn't list it", cachePolicyName)
		}
	}
}

func (e *Edges) ensureFileAccess(ctx context.Context) (id string, err error) {
	created, err := e.client.CreateOriginAccessControl(ctx, &cloudfront.CreateOriginAccessControlInput{OriginAccessControlConfig: &types.OriginAccessControlConfig{
		Name:                          aws.String(fileAccessName),
		OriginAccessControlOriginType: types.OriginAccessControlOriginTypesS3,
		SigningBehavior:               types.OriginAccessControlSigningBehaviorsAlways,
		SigningProtocol:               types.OriginAccessControlSigningProtocolsSigv4,
	}})
	if err == nil {
		return aws.ToString(created.OriginAccessControl.Id), nil
	}
	if !apierror.AlreadyExists(err) {
		return "", apierror.Wrap(err, "create the CloudFront origin access control %s", fileAccessName)
	}
	pages := cloudfront.NewListOriginAccessControlsPaginator(e.client, &cloudfront.ListOriginAccessControlsInput{})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return "", apierror.Wrap(err, "list the CloudFront origin access controls")
		}
		for _, found := range page.OriginAccessControlList.Items {
			if aws.ToString(found.Name) == fileAccessName {
				return aws.ToString(found.Id), nil
			}
		}
	}
	return "", fmt.Errorf("CloudFront has the origin access control %s but doesn't list it", fileAccessName)
}

func tagsOf(tags map[string]string) *types.Tags {
	converted := &types.Tags{}
	for key, value := range tags {
		converted.Items = append(converted.Items, types.Tag{Key: aws.String(key), Value: aws.String(value)})
	}
	return converted
}

func (e *Edges) SetDomains(ctx context.Context, distribution Distribution, domains []string, certificate string) error {
	found, err := e.client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: &distribution.ID})
	if err != nil {
		return apierror.Wrap(err, "read the distribution %s", distribution.ID)
	}
	config := found.DistributionConfig
	if !withDomains(config, domains, certificate) {
		return nil
	}
	_, err = e.client.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{Id: &distribution.ID, IfMatch: found.ETag, DistributionConfig: config})
	if apierror.Code(err) == "CNAMEAlreadyExists" {
		return failure.New(failure.DomainInUse, "another CloudFront distribution already serves one of %s", strings.Join(domains, ", ")).
			WithHint("remove the domain from that distribution, in this AWS account or another, then deploy again").WithCause(err)
	}
	if err != nil {
		return apierror.Wrap(err, "give the distribution %s its domains", distribution.ID)
	}
	return e.awaitDeployed(ctx, distribution.ID)
}

func (e *Edges) Domains(ctx context.Context, distribution Distribution) ([]string, error) {
	found, err := e.client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: &distribution.ID})
	if err != nil {
		return nil, apierror.Wrap(err, "read the distribution %s", distribution.ID)
	}
	if found.DistributionConfig.Aliases == nil {
		return nil, nil
	}
	return found.DistributionConfig.Aliases.Items, nil
}

func sameDomains(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func withDomains(config *types.DistributionConfig, domains []string, certificate string) (changed bool) {
	var current []string
	if config.Aliases != nil {
		current = config.Aliases.Items
	}
	if sameDomains(current, domains) && (len(domains) == 0 || aws.ToString(config.ViewerCertificate.ACMCertificateArn) == certificate) {
		return false
	}
	config.Aliases = &types.Aliases{Quantity: aws.Int32(int32(len(domains))), Items: domains}
	if len(domains) == 0 {
		config.ViewerCertificate = &types.ViewerCertificate{CloudFrontDefaultCertificate: aws.Bool(true)}
		return true
	}
	config.ViewerCertificate = &types.ViewerCertificate{
		ACMCertificateArn:      &certificate,
		SSLSupportMethod:       types.SSLSupportMethodSniOnly,
		MinimumProtocolVersion: types.MinimumProtocolVersionTLSv122021,
	}
	return true
}
