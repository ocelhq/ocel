package command

import (
	"maps"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws"
)

var providers = map[string]provider.Open{"aws": aws.Open}

func findProvider(id string) (provider.Open, error) {
	if id == "" {
		return nil, failure.New(failure.NoProvider, "no provider specified").WithHint("use --provider (available: %s)", availableProviders())
	}
	open, ok := providers[id]
	if !ok {
		return nil, failure.New(failure.UnknownProvider, "unknown provider %q", id).WithHint("available: %s", availableProviders())
	}
	return open, nil
}

func availableProviders() string {
	return strings.Join(slices.Sorted(maps.Keys(providers)), ", ")
}
