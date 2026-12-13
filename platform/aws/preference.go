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

func (p *Provider) chooseKind(ctx context.Context, build provider.Build) (string, error) {
	switch build.Compute {
	case provider.Serverless:
		return p.chooseFunctionKind(ctx, build.App)
	default:
		return "", failure.New(failure.ComputeUnsupported, "the aws provider can't run %s yet", build.Compute).WithHint("it runs serverless")
	}
}

func (p *Provider) chooseFunctionKind(ctx context.Context, app provider.AppID) (string, error) {
	if p.preference == preferEvent {
		return eventKind, nil
	}
	if p.preference == noPreference {
		for _, kind := range kinds {
			if _, exists, err := p.services[kind].FindRepository(ctx, app); err != nil || exists {
				return kind, err
			}
		}
	}
	if !webfunction.AvailableIn(p.account.Region) {
		tell := progress.Note
		if p.preference != noPreference {
			tell = progress.Warn
		}
		tell(ctx, "no Lambda Web Functions in %s; using a Lambda function", p.account.Region)
		return eventKind, nil
	}
	return webKind, nil
}
