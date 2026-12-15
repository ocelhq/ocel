package cloudfront

import (
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

func TestWithDomains(t *testing.T) {
	t.Run("a distribution answers for its domains with their certificate", func(t *testing.T) {
		config := &types.DistributionConfig{ViewerCertificate: &types.ViewerCertificate{CloudFrontDefaultCertificate: aws.Bool(true)}}
		if !withDomains(config, []string{"example.com", "www.example.com"}, "arn:cert") {
			t.Fatal("adding domains changed nothing")
		}
		if got := config.Aliases.Items; !slices.Equal(got, []string{"example.com", "www.example.com"}) || aws.ToInt32(config.Aliases.Quantity) != 2 {
			t.Errorf("aliases: got %v", got)
		}
		if got := config.ViewerCertificate; aws.ToString(got.ACMCertificateArn) != "arn:cert" || got.SSLSupportMethod != types.SSLSupportMethodSniOnly || got.MinimumProtocolVersion != types.MinimumProtocolVersionTLSv122021 || aws.ToBool(got.CloudFrontDefaultCertificate) {
			t.Errorf("certificate: got %+v", got)
		}
		if withDomains(config, []string{"www.example.com", "example.com"}, "arn:cert") {
			t.Error("the same domains changed the distribution")
		}
		if !withDomains(config, nil, "") || aws.ToInt32(config.Aliases.Quantity) != 0 || !aws.ToBool(config.ViewerCertificate.CloudFrontDefaultCertificate) {
			t.Errorf("removing every domain: got %+v, %+v", config.Aliases, config.ViewerCertificate)
		}
	})
}
