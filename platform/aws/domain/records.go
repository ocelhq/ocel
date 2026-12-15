package domain

import (
	"slices"
	"strings"

	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/platform/aws/certificate"
)

func missing(records []dns.Record, issued bool, live []string, found func(dns.Record) bool, reaches func(domain string) bool) (asked, renewal []dns.Record) {
	for _, record := range records {
		isValidation := strings.HasPrefix(record.Name, "_")
		switch {
		case found(record):
		case isValidation && issued:
			renewal = append(renewal, record)
		case !isValidation && slices.Contains(live, record.Name) && reaches(record.Name):
		default:
			asked = append(asked, record)
		}
	}
	return asked, renewal
}

func byHost(hosts map[string]dns.Host, records ...[]dns.Record) map[dns.Host][]dns.Record {
	grouped := map[dns.Host][]dns.Record{}
	for _, record := range slices.Concat(records...) {
		host := hosts[domainOf(record, hosts)]
		grouped[host] = append(grouped[host], record)
	}
	return grouped
}

func domainOf[T any](record dns.Record, domains map[string]T) string {
	if _, ok := domains[record.Name]; ok {
		return record.Name
	}
	_, domain, _ := strings.Cut(record.Name, ".")
	return domain
}

func routing(list []string, target string) []dns.Record {
	var records []dns.Record
	for _, domain := range list {
		records = append(records, dns.Record{Name: domain, Type: "CNAME", Value: target})
	}
	return records
}

func removed(previous, current []string) []string {
	return slices.DeleteFunc(slices.Clone(previous), func(domain string) bool { return slices.Contains(current, domain) })
}

func touched(owned []certificate.Certificate) []string {
	var domains []string
	for _, found := range owned {
		domains = append(domains, found.Domains...)
	}
	slices.Sort(domains)
	return slices.Compact(domains)
}

func forgotten(list []string, target string, owned []certificate.Certificate) map[string][]dns.Record {
	records := map[string][]dns.Record{}
	for _, domain := range list {
		records[domain] = routing([]string{domain}, target)
	}
	for _, found := range owned {
		for _, validation := range found.Validation {
			domain := domainOf(validation, records)
			if existing, ok := records[domain]; ok && !slices.Contains(existing, validation) {
				records[domain] = append(existing, validation)
			}
		}
	}
	return records
}
