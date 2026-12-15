package domain

import (
	"context"
	"os"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/dns/cloudflare"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/platform/aws/route53"
)

func (d *Domains) hostsOf(ctx context.Context, list []string) (map[string]dns.Host, error) {
	hosts := map[string]dns.Host{}
	for _, domain := range list {
		host, ok := d.hosts[domain]
		if !ok {
			var err error
			if host, err = d.hostOf(ctx, domain); err != nil {
				return nil, err
			}
			if err := host.Check(ctx); err != nil {
				return nil, err
			}
			d.hosts[domain] = host
		}
		hosts[domain] = host
	}
	return hosts, nil
}

func (d *Domains) hostOf(ctx context.Context, domain string) (dns.Host, error) {
	zone, err := d.resolver.Zone(ctx, domain)
	if err != nil {
		return nil, failure.New(failure.InvalidConfig, "can't find the DNS zone of %s", domain).
			WithHint("check the domain is registered and has nameservers").WithCause(err)
	}
	if host, ok := d.zones[zone.Apex]; ok {
		return host, nil
	}
	host, err := d.hostIn(ctx, zone)
	if err != nil {
		return nil, err
	}
	d.zones[zone.Apex] = host
	return host, nil
}

func (d *Domains) hostIn(ctx context.Context, zone dns.Zone) (dns.Host, error) {
	if !route53.Serves(zone) {
		return otherHost(zone)
	}
	host, found, err := route53.Find(ctx, d.config, zone)
	if err != nil || !found {
		return &dns.Elsewhere{Zone: zone}, err
	}
	return host, nil
}

func otherHost(zone dns.Zone) (dns.Host, error) {
	if !cloudflare.Serves(zone) {
		return &dns.Elsewhere{Zone: zone}, nil
	}
	token := os.Getenv(cloudflare.TokenVariable)
	if token == "" {
		return nil, failure.New(failure.NotSignedIn, "%s is on Cloudflare, and %s isn't set", zone.Apex, cloudflare.TokenVariable).
			WithHint("make a token from Cloudflare's Edit zone DNS template that includes %s, and set it as %s", zone.Apex, cloudflare.TokenVariable)
	}
	return &cloudflare.DNS{Token: token, Zone: zone.Apex}, nil
}
