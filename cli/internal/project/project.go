package project

import (
	"encoding/json"

	"github.com/ocelhq/ocel/cli/internal/framework"
)

type Project struct {
	Dir      string
	Path     string
	Name     string
	Apps     []App
	Provider *Provider
}

type Provider struct {
	ID      ProviderID
	Options json.RawMessage
}

type App struct {
	Dir        string
	Name       string
	Framework  framework.Framework
	Evidence   string
	Entrypoint string
}
