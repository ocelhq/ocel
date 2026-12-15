package domain

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/aws/smithy-go"
	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/platform/aws/certificate"
)

func TestARemovedDomainTakesItsRecordsWithIt(t *testing.T) {
	validation := func(domain string) dns.Record {
		return dns.Record{Name: "_v." + domain, Type: "CNAME", Value: "_v.acm-validations.aws"}
	}
	certificates := []certificate.Certificate{
		{Validation: []dns.Record{validation("example.com"), validation("old.example.com")}},
		{Validation: []dns.Record{validation("old.example.com"), validation("www.example.com")}},
	}
	got := forgotten([]string{"old.example.com"}, "d1.cloudfront.net", certificates)
	want := map[string][]dns.Record{"old.example.com": {
		{Name: "old.example.com", Type: "CNAME", Value: "d1.cloudfront.net"},
		validation("old.example.com"),
	}}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestOnlyDomainsNoLongerListedAreRemoved(t *testing.T) {
	got := removed([]string{"example.com", "old.example.com", "www.example.com"}, []string{"www.example.com", "example.com"})
	if !slices.Equal(got, []string{"old.example.com"}) {
		t.Errorf("got %v", got)
	}
}

func TestARoutingRecordIsAskedForUntilTheDomainReachesTheApp(t *testing.T) {
	record := dns.Record{Name: "shop.example.com", Type: "CNAME", Value: "d1.cloudfront.net"}
	notFound := func(dns.Record) bool { return false }
	for reaches, want := range map[bool]int{false: 1, true: 0} {
		got, _ := missing([]dns.Record{record}, true, []string{"shop.example.com"}, notFound, func(string) bool { return reaches })
		if len(got) != want {
			t.Errorf("when the domain reaches the app is %v: asked for %v", reaches, got)
		}
	}
}

func TestAValidationRecordGoneAfterIssueIsReportedWithoutWaiting(t *testing.T) {
	record := dns.Record{Name: "_v.shop.example.com", Type: "CNAME", Value: "_v.acm-validations.aws"}
	reaches := func(string) bool { return true }
	for found, want := range map[bool]int{false: 1, true: 0} {
		asked, renewal := missing([]dns.Record{record}, true, nil, func(dns.Record) bool { return found }, reaches)
		if len(asked) != 0 || len(renewal) != want {
			t.Errorf("when the record is found is %v: asked for %v, reported %v", found, asked, renewal)
		}
	}
}

func TestADomainOnAnyOfTheEdgesCertificatesIsCleanedUp(t *testing.T) {
	owned := []certificate.Certificate{{Domains: []string{"a.example.com", "b.example.com"}}, {Domains: []string{"a.example.com", "c.example.com"}}}
	if got := removed(touched(owned), []string{"a.example.com"}); !slices.Equal(got, []string{"b.example.com", "c.example.com"}) {
		t.Errorf("got %v", got)
	}
}

func TestCredentialsThatCantListCertificatesFailOnlyWhileTheAppServesDomains(t *testing.T) {
	denied := &smithy.GenericAPIError{Code: "AccessDeniedException"}
	if err := whenDenied(nil, denied); err != nil {
		t.Errorf("no domains: got %v", err)
	}
	var missing *failure.Error
	if err := whenDenied([]string{"example.com"}, denied); !errors.As(err, &missing) || missing.Code != failure.PermissionMissing {
		t.Errorf("serving example.com: got %v", err)
	}
}

func TestACertificateForDomainsBeingSwappedNamesTheDomainsBeingDropped(t *testing.T) {
	unverified := failure.New(failure.DomainUnverified, "ACM couldn't find the records").WithHint("check the records")
	var got *failure.Error
	if err := swapUnverified([]string{"old.example.com"}, unverified); !errors.As(err, &got) || !strings.Contains(got.Message, "old.example.com") || !strings.Contains(got.Hint, "deploy of its own") {
		t.Errorf("got %v", err)
	}
	refused := failure.New(failure.ReleaseRefused, "ACM refused").WithHint("check")
	if err := swapUnverified([]string{"old.example.com"}, refused); !errors.Is(err, refused) {
		t.Errorf("another failure: got %v", err)
	}
}
