package aws

import (
	"context"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/compute/webfunction"
)

const preferenceVariable = "OCEL_PREFER_LAMBDA_WEB_FUNCTIONS"

type preference string

const (
	noPreference    preference = ""
	preferWeb       preference = "on"
	preferSupported preference = "supported"
	preferEvent     preference = "off"
)

func readPreference(value string) (preference, error) {
	switch p := preference(value); p {
	case noPreference, preferWeb, preferSupported, preferEvent:
		return p, nil
	}
	return "", failure.New(failure.InvalidConfig, "%s can't be %q", preferenceVariable, value).WithHint("set it to on, supported or off")
}

func (p *Provider) chooseKind(ctx context.Context, app provider.AppID) (string, error) {
	if p.preference == preferEvent {
		return eventKind, nil
	}
	if p.preference == noPreference {
		for _, kind := range []string{webKind, eventKind} {
			if _, exists, err := p.functions[kind].FindRepository(ctx, app); err != nil || exists {
				return kind, err
			}
		}
	}
	if !webfunction.AvailableIn(p.account.Region) {
		tell := progress.Note
		if p.preference != noPreference {
			tell = progress.Warn
		}
		tell(ctx, "Lambda Web Functions aren't in %s yet, so %s runs on an ordinary Lambda function", p.account.Region, app.Name)
		return eventKind, nil
	}
	return webKind, nil
}
