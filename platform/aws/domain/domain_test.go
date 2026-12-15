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

func TestForgotten(t *testing.T) {
	t.Run("a removed domain takes its records with it", func(t *testing.T) {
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
	})
}

func TestRemoved(t *testing.T) {
	t.Run("only domains no longer listed are removed", func(t *testing.T) {
		got := removed([]string{"example.com", "old.example.com", "www.example.com"}, []string{"www.example.com", "example.com"})
		if !slices.Equal(got, []string{"old.example.com"}) {
			t.Errorf("got %v", got)
		}
	})
}

func TestMissing(t *testing.T) {
	t.Run("asks for a routing record until the domain reaches the app", func(t *testing.T) {
		record := dns.Record{Name: "shop.example.com", Type: "CNAME", Value: "d1.cloudfront.net"}
		notFound := func(dns.Record) bool { return false }
		for reaches, want := range map[bool]int{false: 1, true: 0} {
			got, _ := missing([]dns.Record{record}, true, []string{"shop.example.com"}, notFound, func(string) bool { return reaches })
			if len(got) != want {
				t.Errorf("when the domain reaches the app is %v: asked for %v", reaches, got)
			}
		}
	})
	t.Run("a validation record gone after issue is reported without waiting", func(t *testing.T) {
		record := dns.Record{Name: "_v.shop.example.com", Type: "CNAME", Value: "_v.acm-validations.aws"}
		reaches := func(string) bool { return true }
		for found, want := range map[bool]int{false: 1, true: 0} {
			asked, renewal := missing([]dns.Record{record}, true, nil, func(dns.Record) bool { return found }, reaches)
			if len(asked) != 0 || len(renewal) != want {
				t.Errorf("when the record is found is %v: asked for %v, reported %v", found, asked, renewal)
			}
		}
	})
}

func TestTouched(t *testing.T) {
	t.Run("a domain on any of the edge's certificates is cleaned up", func(t *testing.T) {
		owned := []certificate.Certificate{{Domains: []string{"a.example.com", "b.example.com"}}, {Domains: []string{"a.example.com", "c.example.com"}}}
		if got := removed(touched(owned), []string{"a.example.com"}); !slices.Equal(got, []string{"b.example.com", "c.example.com"}) {
			t.Errorf("got %v", got)
		}
	})
}

func TestWhenDenied(t *testing.T) {
	t.Run("credentials that can't list certificates fail only while the app serves domains", func(t *testing.T) {
		denied := &smithy.GenericAPIError{Code: "AccessDeniedException"}
		if err := whenDenied(nil, denied); err != nil {
			t.Errorf("no domains: got %v", err)
		}
		var missing *failure.Error
		if err := whenDenied([]string{"example.com"}, denied); !errors.As(err, &missing) || missing.Code != failure.PermissionMissing {
			t.Errorf("serving example.com: got %v", err)
		}
	})
}

func TestSwapUnverified(t *testing.T) {
	t.Run("a certificate for domains being swapped names the domains being dropped", func(t *testing.T) {
		unverified := failure.New(failure.DomainUnverified, "ACM couldn't find the records").WithHint("check the records")
		var got *failure.Error
		if err := swapUnverified([]string{"old.example.com"}, unverified); !errors.As(err, &got) || !strings.Contains(got.Message, "old.example.com") || !strings.Contains(got.Hint, "deploy of its own") {
			t.Errorf("got %v", err)
		}
		refused := failure.New(failure.ReleaseRefused, "ACM refused").WithHint("check")
		if err := swapUnverified([]string{"old.example.com"}, refused); !errors.Is(err, refused) {
			t.Errorf("another failure: got %v", err)
		}
	})
}
