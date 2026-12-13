package command

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws"
)

var providers = map[string]provider.Definition{"aws": aws.Definition}

func findProvider(id string) (provider.Definition, error) {
	if id == "" {
		return provider.Definition{}, failure.New(failure.NoProvider, "no provider specified").WithHint("use --provider (available: %s)", availableProviders())
	}
	definition, ok := providers[id]
	if !ok {
		return provider.Definition{}, failure.New(failure.UnknownProvider, "unknown provider %q", id).WithHint("available: %s", availableProviders())
	}
	return definition, nil
}

func addProviderFlag(cmd *cobra.Command, id *string, usage string) {
	cmd.Flags().StringVarP(id, "provider", "p", "", fmt.Sprintf("%s (available: %s)", usage, availableProviders()))
}

func availableProviders() string {
	return strings.Join(slices.Sorted(maps.Keys(providers)), ", ")
}
