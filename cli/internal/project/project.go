package project

import (
	"encoding/json"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/framework"
	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/provider"
)

const environment = "production"

type Project struct {
	Dir      string
	Apps     []App
	Provider Provider
}

func (a App) ID() provider.AppID {
	return provider.AppID{Name: a.Name, Environment: environment}
}

type Provider struct {
	ID      string
	Options json.RawMessage
}

type App struct {
	Dir           string
	Name          string
	NameIsGuessed bool
	Entrypoint    string
	Compute       provider.Compute
	Framework     framework.Framework
	Evidence      string
	Builder       build.Builder

	files               source.Dir
	configuredFramework framework.ID
}
