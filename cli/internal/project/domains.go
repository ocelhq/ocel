package project

import (
	"slices"
	"strings"

	"github.com/ocelhq/ocel/pkg/failure"
)

const mostDomains = 10

func readDomains(listed []string) ([]string, error) {
	if len(listed) > mostDomains {
		return nil, failure.New(failure.InvalidConfig, "an app can have up to %d domains, and this one lists %d", mostDomains, len(listed)).
			WithHint("keep the %d that matter most in \"domains\"", mostDomains)
	}
	var domains []string
	for _, raw := range listed {
		domain := strings.TrimSuffix(strings.ToLower(raw), ".")
		switch {
		case strings.HasPrefix(domain, "*."):
			return nil, failure.New(failure.InvalidConfig, "%q is a wildcard, and ocel can't serve one yet", raw).
				WithHint("list each domain the app serves")
		case !isDomain(domain):
			return nil, failure.New(failure.InvalidConfig, "%q isn't a domain", raw).
				WithHint("write the domain alone, like \"example.com\" or \"www.example.com\"")
		case slices.Contains(domains, domain):
			return nil, failure.New(failure.InvalidConfig, "%q is listed twice", domain).
				WithHint("remove one from \"domains\"")
		}
		domains = append(domains, domain)
	}
	return domains, nil
}

func isDomain(domain string) bool {
	labels := strings.Split(domain, ".")
	if len(labels) < 2 || len(domain) > 253 {
		return false
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return true
}
