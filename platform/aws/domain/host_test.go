package domain

import (
	"errors"
	"testing"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/dns/cloudflare"
	"github.com/ocelhq/ocel/pkg/failure"
)

var onCloudflare = dns.Zone{Apex: "example.com", Nameservers: []string{"lakas.ns.cloudflare.com", "zoe.ns.cloudflare.com"}}

func TestADomainOnCloudflareIsSetWithTheToken(t *testing.T) {
	t.Setenv(cloudflare.TokenVariable, "secret")
	host, err := (&Domains{}).hostIn(t.Context(), onCloudflare)
	if got, ok := host.(*cloudflare.DNS); err != nil || !ok || got.Token != "secret" || got.Zone != "example.com" {
		t.Errorf("got %#v, %v", host, err)
	}
}

func TestADomainOnCloudflareWithoutATokenSaysWhatToSet(t *testing.T) {
	t.Setenv(cloudflare.TokenVariable, "")
	_, err := (&Domains{}).hostIn(t.Context(), onCloudflare)
	var missing *failure.Error
	if !errors.As(err, &missing) || missing.Code != failure.NotSignedIn || missing.Message != "example.com is on Cloudflare, and CLOUDFLARE_API_TOKEN isn't set" {
		t.Errorf("got %v", err)
	}
}

func TestADomainAnywhereElseIsAskedForItsRecords(t *testing.T) {
	zone := dns.Zone{Apex: "example.com", Nameservers: []string{"ns1.registrar.example"}}
	host, err := (&Domains{}).hostIn(t.Context(), zone)
	if got, ok := host.(*dns.Elsewhere); err != nil || !ok || got.Zone.Apex != "example.com" {
		t.Errorf("got %#v, %v", host, err)
	}
}
