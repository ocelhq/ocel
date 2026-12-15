package dns

import (
	"context"
	"fmt"
	"strings"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
)

type Elsewhere struct {
	Zone Zone
}

func (e *Elsewhere) Name() string { return "the DNS host of " + e.Zone.Apex }

func (e *Elsewhere) Set(ctx context.Context, _ string, records []Record) error {
	width := 0
	for _, record := range records {
		width = max(width, len(record.Name))
	}
	lines := []string{fmt.Sprintf("Add these records to %s at its DNS host:", e.Zone.Apex)}
	atApex := false
	for _, record := range records {
		typ := record.Type
		if record.Name == e.Zone.Apex && typ == "CNAME" {
			typ, atApex = "ALIAS", true
		}
		lines = append(lines, fmt.Sprintf("%-5s  %-*s  %s", typ, width, record.Name, record.Value))
	}
	if atApex {
		lines = append(lines, fmt.Sprintf("For %s itself, the host has to offer ALIAS, ANAME or CNAME flattening.", e.Zone.Apex))
	}
	progress.Ask(ctx, "%s", strings.Join(lines, "\n"))
	return nil
}

func (e *Elsewhere) Check(context.Context) error { return nil }

func (e *Elsewhere) ListResources(context.Context, string, []Record) ([]resource.Resource, error) {
	return nil, nil
}

func (e *Elsewhere) Delete(ctx context.Context, _ string, records []Record) error {
	for _, record := range records {
		progress.Warn(ctx, "ocel no longer uses the %s record %s, so you can remove it at %s's DNS host", record.Type, record.Name, e.Zone.Apex)
	}
	return nil
}
