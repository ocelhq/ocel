package command

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws"
)

var providers = map[string]provider.Open{"aws": aws.Open}

func openProvider(ctx context.Context, p project.Provider, report func(string)) (provider.Provider, error) {
	if p.ID == "" {
		return nil, clierror.New(clierror.NoProvider, "no provider specified").WithHint("use --provider (available: %s)", availableProviders())
	}
	open, ok := providers[p.ID]
	if !ok {
		return nil, clierror.New(clierror.UnknownProvider, "unknown provider %q", p.ID).WithHint("available: %s", availableProviders())
	}
	return open(ctx, provider.Settings{Options: p.Options, Report: report})
}

func availableProviders() string {
	return strings.Join(slices.Sorted(maps.Keys(providers)), ", ")
}
