package certificate

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/smithy-go"

	"github.com/ocelhq/ocel/pkg/dns"
)

type fakeCertificate struct {
	arn     string
	domains []string
	tags    map[string]string
	status  types.CertificateStatus
}

type fakeACM struct {
	denied       bool
	certificates []*fakeCertificate
	requested    int
	describes    int
	tokens       []string
}

func (f *fakeACM) find(arn *string) *fakeCertificate {
	for _, c := range f.certificates {
		if c.arn == aws.ToString(arn) {
			return c
		}
	}
	return nil
}

func (f *fakeACM) ListCertificates(context.Context, *acm.ListCertificatesInput, ...func(*acm.Options)) (*acm.ListCertificatesOutput, error) {
	if f.denied {
		return nil, &smithy.GenericAPIError{Code: "AccessDeniedException"}
	}
	var listed []types.CertificateSummary
	for _, c := range f.certificates {
		listed = append(listed, types.CertificateSummary{CertificateArn: aws.String(c.arn), SubjectAlternativeNameSummaries: c.domains, Status: c.status})
	}
	return &acm.ListCertificatesOutput{CertificateSummaryList: listed}, nil
}

func (f *fakeACM) ListTagsForCertificate(_ context.Context, in *acm.ListTagsForCertificateInput, _ ...func(*acm.Options)) (*acm.ListTagsForCertificateOutput, error) {
	var tags []types.Tag
	for key, value := range f.find(in.CertificateArn).tags {
		tags = append(tags, types.Tag{Key: aws.String(key), Value: aws.String(value)})
	}
	return &acm.ListTagsForCertificateOutput{Tags: tags}, nil
}

func (f *fakeACM) RequestCertificate(_ context.Context, in *acm.RequestCertificateInput, _ ...func(*acm.Options)) (*acm.RequestCertificateOutput, error) {
	f.requested++
	f.tokens = append(f.tokens, aws.ToString(in.IdempotencyToken))
	tags := map[string]string{}
	for _, tag := range in.Tags {
		tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}
	domains := append([]string{aws.ToString(in.DomainName)}, slices.DeleteFunc(slices.Clone(in.SubjectAlternativeNames), func(d string) bool { return d == aws.ToString(in.DomainName) })...)
	created := &fakeCertificate{arn: fmt.Sprint("arn:new", f.requested), domains: domains, tags: tags, status: types.CertificateStatusPendingValidation}
	f.certificates = append(f.certificates, created)
	return &acm.RequestCertificateOutput{CertificateArn: aws.String(created.arn)}, nil
}

func (f *fakeACM) DescribeCertificate(_ context.Context, in *acm.DescribeCertificateInput, _ ...func(*acm.Options)) (*acm.DescribeCertificateOutput, error) {
	f.describes++
	c := f.find(in.CertificateArn)
	var validations []types.DomainValidation
	for _, domain := range c.domains {
		validation := types.DomainValidation{DomainName: aws.String(domain)}
		if f.describes > 1 {
			validation.ResourceRecord = &types.ResourceRecord{Name: aws.String("_v." + domain + "."), Type: types.RecordTypeCname, Value: aws.String("_v.acm-validations.aws.")}
		}
		validations = append(validations, validation)
	}
	if c.status == types.CertificateStatusPendingValidation && f.describes > 2 {
		c.status = types.CertificateStatusIssued
	}
	return &acm.DescribeCertificateOutput{Certificate: &types.CertificateDetail{CertificateArn: in.CertificateArn, Status: c.status, DomainValidationOptions: validations}}, nil
}

func (f *fakeACM) DeleteCertificate(_ context.Context, in *acm.DeleteCertificateInput, _ ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error) {
	f.certificates = slices.DeleteFunc(f.certificates, func(c *fakeCertificate) bool { return c.arn == aws.ToString(in.CertificateArn) })
	return &acm.DeleteCertificateOutput{}, nil
}

const edge = "ocel-shop-production-web-us-west-2"

func newCertificates(fake *fakeACM) *Certificates {
	return &Certificates{client: fake, wait: time.Millisecond}
}

func TestCertificates_List(t *testing.T) {
	t.Run("credentials that can't list certificates are told so", func(t *testing.T) {
		if _, err := newCertificates(&fakeACM{denied: true}).List(t.Context(), "ocel-shop"); !Denied(err) {
			t.Errorf("got %v", err)
		}
	})
}

func TestCertificates_Ensure(t *testing.T) {
	t.Run("one certificate covers every domain", func(t *testing.T) {
		fake := &fakeACM{}
		got, err := newCertificates(fake).Ensure(t.Context(), edge, []string{"example.com", "www.example.com"}, map[string]string{"ocel:app": "web"})
		if err != nil {
			t.Fatal(err)
		}
		if fake.requested != 1 || !slices.Equal(fake.certificates[0].domains, []string{"example.com", "www.example.com"}) || fake.certificates[0].tags[ownerTag] != edge || fake.certificates[0].tags[nameTag] != edge || fake.certificates[0].tags["ocel:app"] != "web" {
			t.Errorf("requested %+v", fake.certificates[0])
		}
		want := []dns.Record{
			{Name: "_v.example.com", Type: "CNAME", Value: "_v.acm-validations.aws"},
			{Name: "_v.www.example.com", Type: "CNAME", Value: "_v.acm-validations.aws"},
		}
		if got.ARN != "arn:new1" || !slices.Equal(got.Validation, want) {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("the certificate for the same domains is kept", func(t *testing.T) {
		fake := &fakeACM{certificates: []*fakeCertificate{
			{arn: "arn:other", domains: []string{"www.example.com", "example.com"}, tags: map[string]string{ownerTag: "another-app"}, status: types.CertificateStatusIssued},
			{arn: "arn:ours", domains: []string{"www.example.com", "example.com"}, tags: map[string]string{ownerTag: edge}, status: types.CertificateStatusIssued},
		}}
		got, err := newCertificates(fake).Ensure(t.Context(), edge, []string{"example.com", "www.example.com"}, nil)
		if err != nil || got.ARN != "arn:ours" || fake.requested != 0 {
			t.Errorf("got %+v, %v after %d requests", got, err, fake.requested)
		}
	})
	t.Run("a changed list of domains gets a new certificate", func(t *testing.T) {
		fake := &fakeACM{certificates: []*fakeCertificate{
			{arn: "arn:ours", domains: []string{"example.com"}, tags: map[string]string{ownerTag: edge}, status: types.CertificateStatusIssued},
		}}
		got, err := newCertificates(fake).Ensure(t.Context(), edge, []string{"example.com", "www.example.com"}, nil)
		if err != nil || got.ARN != "arn:new1" {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	t.Run("a refused certificate is replaced before it is deleted", func(t *testing.T) {
		domains := []string{"example.com", "www.example.com"}
		fake := &fakeACM{certificates: []*fakeCertificate{
			{arn: "arn:failed", domains: domains, tags: map[string]string{ownerTag: edge}, status: types.CertificateStatusFailed},
		}}
		got, err := newCertificates(fake).Ensure(t.Context(), edge, domains, nil)
		if err != nil || got.ARN != "arn:new1" {
			t.Errorf("got %+v, %v", got, err)
		}
		if fake.find(aws.String("arn:failed")) == nil {
			t.Error("the refused certificate is gone while CloudFront may still serve it")
		}
		if len(fake.tokens) != 1 || fake.tokens[0] == token(edge, domains) {
			t.Errorf("requested with %v, want a token ACM hasn't seen with these domains", fake.tokens)
		}
	})
	t.Run("a pending certificate is kept with every record", func(t *testing.T) {
		domains := []string{"example.com", "www.example.com"}
		fake := &fakeACM{certificates: []*fakeCertificate{
			{arn: "arn:pending", domains: domains, tags: map[string]string{ownerTag: edge}, status: types.CertificateStatusPendingValidation},
		}}
		got, err := newCertificates(fake).Ensure(t.Context(), edge, domains, nil)
		if err != nil || got.ARN != "arn:pending" || len(got.Validation) != 2 || fake.requested != 0 {
			t.Errorf("got %+v, %v after %d requests", got, err, fake.requested)
		}
	})
}

func TestCertificates_AwaitIssued(t *testing.T) {
	t.Run("a certificate is issued once its records are found", func(t *testing.T) {
		fake := &fakeACM{}
		certificates := newCertificates(fake)
		got, err := certificates.Ensure(t.Context(), edge, []string{"example.com"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := certificates.AwaitIssued(t.Context(), got.ARN, time.Second); err != nil {
			t.Fatal(err)
		}
		if fake.certificates[0].status != types.CertificateStatusIssued {
			t.Errorf("got %s", fake.certificates[0].status)
		}
	})
}

func TestCertificates_DeleteExcept(t *testing.T) {
	t.Run("only the app's other certificates are deleted", func(t *testing.T) {
		fake := &fakeACM{certificates: []*fakeCertificate{
			{arn: "arn:old", domains: []string{"example.com"}, tags: map[string]string{ownerTag: edge}},
			{arn: "arn:live", domains: []string{"example.com", "www.example.com"}, tags: map[string]string{ownerTag: edge}},
			{arn: "arn:theirs", domains: []string{"example.org"}, tags: map[string]string{ownerTag: "another-app"}},
			{arn: "arn:named", domains: []string{"example.net"}, tags: map[string]string{"Name": edge}},
		}}
		if err := newCertificates(fake).DeleteExcept(t.Context(), edge, "arn:live"); err != nil {
			t.Fatal(err)
		}
		var left []string
		for _, c := range fake.certificates {
			left = append(left, c.arn)
		}
		if !slices.Equal(left, []string{"arn:live", "arn:theirs", "arn:named"}) {
			t.Errorf("left %v", left)
		}
	})
}
