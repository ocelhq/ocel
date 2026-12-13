package project

import (
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/clierror"
)

type ProviderID string

const (
	ProviderIDAWS ProviderID = "aws"
)

func Providers() []ProviderID {
	return []ProviderID{ProviderIDAWS}
}

func AvailableProviders() string {
	var names []string
	for _, id := range Providers() {
		names = append(names, string(id))
	}
	return strings.Join(names, ", ")
}

func (id ProviderID) Validate() error {
	if !slices.Contains(Providers(), id) {
		return clierror.New(clierror.UnknownProvider, "unknown provider %q", string(id)).WithHint("available: %s", AvailableProviders())
	}
	return nil
}
