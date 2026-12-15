package certificate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/apierror"
)

const (
	Region          = "us-east-1"
	certificateType = "aws:acm:Certificate"
	nameTag         = "Name"
	ownerTag        = "ocel:edge"
	recordsTimeout  = time.Minute
	inUseTimeout    = 5 * time.Minute
)

type client interface {
	ListCertificates(ctx context.Context, in *acm.ListCertificatesInput, opts ...func(*acm.Options)) (*acm.ListCertificatesOutput, error)
	ListTagsForCertificate(ctx context.Context, in *acm.ListTagsForCertificateInput, opts ...func(*acm.Options)) (*acm.ListTagsForCertificateOutput, error)
	RequestCertificate(ctx context.Context, in *acm.RequestCertificateInput, opts ...func(*acm.Options)) (*acm.RequestCertificateOutput, error)
	DescribeCertificate(ctx context.Context, in *acm.DescribeCertificateInput, opts ...func(*acm.Options)) (*acm.DescribeCertificateOutput, error)
	DeleteCertificate(ctx context.Context, in *acm.DeleteCertificateInput, opts ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error)
}

type Certificates struct {
	client client
	wait   time.Duration
}

type Certificate struct {
	ARN        string
	Domains    []string
	Validation []dns.Record
	Issued     bool

	status types.CertificateStatus
}

func New(cfg aws.Config) *Certificates {
	return &Certificates{client: acm.NewFromConfig(cfg, func(o *acm.Options) { o.Region = Region }), wait: 5 * time.Second}
}

func (c *Certificates) Ensure(ctx context.Context, edge string, domains []string, tags map[string]string) (Certificate, error) {
	owned, err := c.List(ctx, edge)
	if err != nil {
		return Certificate{}, err
	}
	var replaced []string
	for _, found := range owned {
		switch {
		case !sameDomains(found.Domains, domains):
		case refused(found.status):
			replaced = append(replaced, found.ARN)
		case found.Issued:
			return found, nil
		default:
			return c.awaitRecords(ctx, found.ARN, domains)
		}
	}
	requested, err := c.client.RequestCertificate(ctx, &acm.RequestCertificateInput{
		DomainName:              &domains[0],
		SubjectAlternativeNames: domains,
		ValidationMethod:        types.ValidationMethodDns,
		IdempotencyToken:        aws.String(token(edge, slices.Concat(domains, replaced))),
		Tags:                    tagsOf(edge, tags),
	})
	if err != nil {
		return Certificate{}, apierror.Wrap(err, "request a certificate for %s", strings.Join(domains, ", "))
	}
	arn := aws.ToString(requested.CertificateArn)
	progress.ReportCreated(ctx, certificateType, domains[0])
	return c.awaitRecords(ctx, arn, domains)
}

func (c *Certificates) awaitRecords(ctx context.Context, arn string, domains []string) (Certificate, error) {
	for deadline := time.Now().Add(recordsTimeout); ; {
		found, err := c.describe(ctx, arn)
		if err != nil || len(found.Validation) == len(domains) {
			return found, err
		}
		if time.Now().After(deadline) {
			return Certificate{}, failure.New(failure.PlatformUnavailable, "ACM didn't give the records that prove %s is yours", strings.Join(domains, ", ")).WithHint("deploy again in a minute")
		}
		if err := sleep(ctx, c.wait); err != nil {
			return Certificate{}, err
		}
	}
}

func refused(status types.CertificateStatus) bool {
	return slices.Contains([]types.CertificateStatus{
		types.CertificateStatusFailed,
		types.CertificateStatusValidationTimedOut,
		types.CertificateStatusRevoked,
		types.CertificateStatusExpired,
		types.CertificateStatusInactive,
	}, status)
}

func (c *Certificates) AwaitIssued(ctx context.Context, arn string, timeout time.Duration) (err error) {
	ctx, end := progress.Start(ctx, "waiting for the certificate")
	defer end(&err)
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); {
		found, err := c.client.DescribeCertificate(ctx, &acm.DescribeCertificateInput{CertificateArn: &arn})
		if err != nil {
			return apierror.Wrap(err, "read the certificate %s", arn)
		}
		switch found.Certificate.Status {
		case types.CertificateStatusIssued:
			return nil
		case types.CertificateStatusPendingValidation:
		default:
			return failure.New(failure.ReleaseRefused, "ACM refused the certificate for %s: %s", aws.ToString(found.Certificate.DomainName), found.Certificate.Status).
				WithHint("check the domains are spelled right and that CAA records, if any, allow amazon.com")
		}
		if err := sleep(ctx, c.wait); err != nil {
			return err
		}
	}
	return failure.New(failure.DomainUnverified, "ACM couldn't find the records that prove the domains are yours").
		WithHint("check the records above are at the domain's DNS host, then deploy again")
}

func (c *Certificates) List(ctx context.Context, edge string) ([]Certificate, error) {
	var owned []Certificate
	pages := acm.NewListCertificatesPaginator(c.client, &acm.ListCertificatesInput{})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, apierror.Wrap(err, "list the ACM certificates")
		}
		for _, summary := range page.CertificateSummaryList {
			arn := aws.ToString(summary.CertificateArn)
			tags, err := c.client.ListTagsForCertificate(ctx, &acm.ListTagsForCertificateInput{CertificateArn: &arn})
			if err != nil {
				return nil, apierror.Wrap(err, "read the tags of the certificate %s", arn)
			}
			if !slices.ContainsFunc(tags.Tags, func(tag types.Tag) bool { return aws.ToString(tag.Key) == ownerTag && aws.ToString(tag.Value) == edge }) {
				continue
			}
			found, err := c.describe(ctx, arn)
			if err != nil {
				return nil, err
			}
			owned = append(owned, found)
		}
	}
	return owned, nil
}

func (c *Certificates) describe(ctx context.Context, arn string) (Certificate, error) {
	found, err := c.client.DescribeCertificate(ctx, &acm.DescribeCertificateInput{CertificateArn: &arn})
	if err != nil {
		return Certificate{}, apierror.Wrap(err, "read the certificate %s", arn)
	}
	certificate := Certificate{ARN: arn, Issued: found.Certificate.Status == types.CertificateStatusIssued, status: found.Certificate.Status}
	for _, validation := range found.Certificate.DomainValidationOptions {
		certificate.Domains = append(certificate.Domains, aws.ToString(validation.DomainName))
		if record := validation.ResourceRecord; record != nil {
			certificate.Validation = append(certificate.Validation, dns.Record{
				Name:  strings.TrimSuffix(aws.ToString(record.Name), "."),
				Type:  string(record.Type),
				Value: strings.TrimSuffix(aws.ToString(record.Value), "."),
			})
		}
	}
	return certificate, nil
}

func (c *Certificates) DeleteExcept(ctx context.Context, edge, keep string) error {
	owned, err := c.List(ctx, edge)
	if err != nil {
		return err
	}
	for _, found := range owned {
		if found.ARN == keep {
			continue
		}
		if err := c.delete(ctx, found); err != nil {
			return err
		}
	}
	return nil
}

func (c *Certificates) delete(ctx context.Context, certificate Certificate) error {
	for deadline := time.Now().Add(inUseTimeout); ; {
		_, err := c.client.DeleteCertificate(ctx, &acm.DeleteCertificateInput{CertificateArn: &certificate.ARN})
		switch {
		case err == nil:
			progress.ReportDeleted(ctx, certificateType, strings.Join(certificate.Domains, ", "))
			return nil
		case apierror.IsNotFound(err):
			return nil
		case apierror.Code(err) != "ResourceInUseException" || time.Now().After(deadline):
			return apierror.Wrap(err, "delete the certificate %s", certificate.ARN)
		}
		if err := sleep(ctx, c.wait); err != nil {
			return err
		}
	}
}

func (c *Certificates) ListResources(ctx context.Context, edge string) ([]resource.Resource, error) {
	owned, err := c.List(ctx, edge)
	var resources []resource.Resource
	for _, found := range owned {
		resources = append(resources, resource.New(certificateType, strings.Join(found.Domains, ", ")))
	}
	return resources, err
}

func Denied(err error) bool { return apierror.Code(err) == "AccessDeniedException" }

func sameDomains(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func token(edge string, domains []string) string {
	sum := sha256.Sum256([]byte(edge + " " + strings.Join(domains, " ")))
	return hex.EncodeToString(sum[:])[:32]
}

func tagsOf(edge string, tags map[string]string) []types.Tag {
	listed := []types.Tag{{Key: aws.String(nameTag), Value: aws.String(edge)}, {Key: aws.String(ownerTag), Value: aws.String(edge)}}
	for _, key := range slices.Sorted(maps.Keys(tags)) {
		listed = append(listed, types.Tag{Key: aws.String(key), Value: aws.String(tags[key])})
	}
	return listed
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
