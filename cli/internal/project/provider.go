package project

import (
	"fmt"
	"slices"
	"strings"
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
		return fmt.Errorf("unknown provider %q (available: %s)", string(id), AvailableProviders())
	}
	return nil
}
