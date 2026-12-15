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
	ID            provider.ProjectID
	NameIsGuessed bool
	Dir           string
	Apps          []App
	Provider      Provider
}

type Provider struct {
	ID      string
	Options json.RawMessage
}

type App struct {
	ID         provider.AppID
	Dir        string
	Entrypoint string
	Domains    []string
	Compute    provider.Compute
	Framework  framework.Framework
	Evidence   string
	Builder    build.Builder

	files               source.Dir
	configuredFramework framework.ID
}
