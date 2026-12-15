package domain

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/certificate"
	"github.com/ocelhq/ocel/platform/aws/cloudfront"
)

const (
	issuedByHostTimeout = 10 * time.Minute
	issuedByUserTimeout = 30 * time.Minute
)

type Domains struct {
	config       aws.Config
	certificates *certificate.Certificates
	edges        *cloudfront.Edges
	resolver     dns.Resolver
	zones        map[string]dns.Host
	hosts        map[string]dns.Host
}

func New(config aws.Config, certificates *certificate.Certificates, edges *cloudfront.Edges, resolver dns.Resolver) *Domains {
	return &Domains{
		config:       config,
		certificates: certificates,
		edges:        edges,
		resolver:     resolver,
		zones:        map[string]dns.Host{},
		hosts:        map[string]dns.Host{},
	}
}

type Edge struct {
	Name         string
	Owner        string
	Distribution cloudfront.Distribution
}

type Change struct {
	List        []string
	Certificate string
}

func (d *Domains) Check(ctx context.Context, list []string) error {
	_, err := d.hostsOf(ctx, list)
	return err
}

func (d *Domains) Request(ctx context.Context, edge string, list []string, tags map[string]string) error {
	if len(list) == 0 {
		return nil
	}
	_, err := d.certificates.Ensure(ctx, edge, list, tags)
	return err
}

func (d *Domains) Prepare(ctx context.Context, edge Edge, list []string, tags map[string]string) (_ *Change, err error) {
	if len(list) == 0 {
		return &Change{}, nil
	}
	ctx, end := progress.Start(ctx, "preparing %s", strings.Join(list, ", "))
	defer end(&err)
	hosts, err := d.hostsOf(ctx, list)
	if err != nil {
		return nil, err
	}
	live, err := d.edges.Domains(ctx, edge.Distribution)
	if err != nil {
		return nil, err
	}
	found := func(record dns.Record) bool {
		value, err := d.resolver.CNAME(ctx, record.Name)
		return err == nil && value == record.Value
	}
	attached := append(slices.Clone(list), removed(live, list)...)
	issued, err := d.certificates.Ensure(ctx, edge.Name, list, tags)
	if err != nil {
		return nil, err
	}
	bridge := issued
	if len(attached) > len(list) {
		if bridge, err = d.certificates.Ensure(ctx, edge.Name, attached, tags); err != nil {
			return nil, err
		}
	}
	asked, err := d.setRecords(ctx, edge, list, hosts, issued, live, found)
	if err != nil {
		return nil, err
	}
	timeout := issuedByHostTimeout
	if asked {
		timeout = issuedByUserTimeout
	}
	if !issued.Issued {
		if err := d.certificates.AwaitIssued(ctx, issued.ARN, timeout); err != nil {
			return nil, err
		}
	}
	if !bridge.Issued && bridge.ARN != issued.ARN {
		if err := d.certificates.AwaitIssued(ctx, bridge.ARN, timeout); err != nil {
			return nil, swapUnverified(removed(live, list), err)
		}
	}
	if err := d.edges.SetDomains(ctx, edge.Distribution, attached, bridge.ARN); err != nil {
		return nil, err
	}
	if err := d.awaitReached(ctx, edge, list); err != nil {
		return nil, err
	}
	return &Change{List: list, Certificate: issued.ARN}, nil
}

func (d *Domains) setRecords(ctx context.Context, edge Edge, list []string, hosts map[string]dns.Host, issued certificate.Certificate, live []string, found func(dns.Record) bool) (asked bool, err error) {
	client := d.resolver.Client()
	reaches := func(domain string) bool { return reachedEdge(ctx, client, domain) == edge.Name }
	var taken []string
	for host, records := range byHost(hosts, issued.Validation, routing(list, edge.Distribution.Domain())) {
		if _, ok := host.(*dns.Elsewhere); ok {
			missing, renewal := missing(records, issued.Issued, live, found, reaches)
			for _, record := range renewal {
				progress.Warn(ctx, "the %s record %s → %s is gone, and Amazon needs it to renew the certificate; add it back at %s", record.Type, record.Name, record.Value, host.Name())
			}
			if len(missing) == 0 {
				continue
			}
			asked, records = true, missing
		}
		err := host.Set(ctx, edge.Owner, records)
		var takenError *dns.TakenError
		switch {
		case errors.As(err, &takenError):
			taken = append(taken, fmt.Sprintf("%s at %s", takenError.Error(), host.Name()))
		case err != nil:
			return false, err
		}
	}
	if len(taken) > 0 {
		slices.Sort(taken)
		return false, failure.New(failure.DomainTaken, "%s", strings.Join(taken, "; ")).
			WithHint("remove the record ocel didn't add, or take the domain out of ocel.json, then deploy again")
	}
	return asked, nil
}

func (d *Domains) Retire(ctx context.Context, edge Edge, change *Change) error {
	owned, err := d.Owned(ctx, edge)
	if err != nil || len(owned) == 0 {
		return err
	}
	if err := d.edges.SetDomains(ctx, edge.Distribution, change.List, change.Certificate); err != nil {
		return err
	}
	return d.forget(ctx, edge, removed(touched(owned), change.List), owned, change.Certificate)
}

func (d *Domains) Destroy(ctx context.Context, edge Edge) error {
	owned, err := d.Owned(ctx, edge)
	if err != nil || len(owned) == 0 {
		return err
	}
	return d.forget(ctx, edge, touched(owned), owned, "")
}

func (d *Domains) Resources(ctx context.Context, edge Edge) ([]resource.Resource, error) {
	owned, err := d.Owned(ctx, edge)
	if err != nil || len(owned) == 0 {
		return nil, err
	}
	var resources []resource.Resource
	for domain, records := range forgotten(touched(owned), edge.Distribution.Domain(), owned) {
		host, err := d.hostOf(ctx, domain)
		if err != nil {
			return nil, err
		}
		found, err := host.ListResources(ctx, edge.Owner, records)
		if err != nil {
			return nil, err
		}
		resources = append(resources, found...)
	}
	slices.SortFunc(resources, func(a, b resource.Resource) int { return strings.Compare(a.String(), b.String()) })
	certificates, err := d.certificates.ListResources(ctx, edge.Name)
	return append(resources, certificates...), err
}

func (d *Domains) forget(ctx context.Context, edge Edge, list []string, owned []certificate.Certificate, keep string) error {
	for domain, records := range forgotten(list, edge.Distribution.Domain(), owned) {
		host, err := d.hostOf(ctx, domain)
		if err != nil {
			return err
		}
		if err := host.Delete(ctx, edge.Owner, records); err != nil {
			return err
		}
	}
	return d.certificates.DeleteExcept(ctx, edge.Name, keep)
}

func (d *Domains) Owned(ctx context.Context, edge Edge) ([]certificate.Certificate, error) {
	owned, err := d.certificates.List(ctx, edge.Name)
	if !certificate.Denied(err) {
		return owned, err
	}
	var live []string
	if edge.Distribution.ID != "" {
		var found error
		if live, found = d.edges.Domains(ctx, edge.Distribution); found != nil && !apierror.IsNotFound(found) {
			return nil, found
		}
	}
	return nil, whenDenied(live, err)
}

func whenDenied(live []string, err error) error {
	if len(live) == 0 {
		return nil
	}
	return failure.New(failure.PermissionMissing, "the app serves %s, and these AWS credentials can't list ACM certificates", strings.Join(live, ", ")).
		WithHint("allow acm:ListCertificates, then deploy again").WithCause(err)
}

func swapUnverified(dropped []string, err error) error {
	var unverified *failure.Error
	if !errors.As(err, &unverified) || unverified.Code != failure.DomainUnverified {
		return err
	}
	return failure.New(failure.DomainUnverified, "ACM couldn't validate %s, which this deploy drops, so the domains can't be swapped", strings.Join(dropped, ", ")).
		WithHint("drop %s in a deploy of its own, then deploy again with the new domains", strings.Join(dropped, ", ")).WithCause(err)
}
