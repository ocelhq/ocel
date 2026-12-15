package provider

import (
	"context"
	"encoding/json"

	"github.com/ocelhq/ocel/pkg/resource"
)

type Provider interface {
	Destination() string
	FindProject(ctx context.Context, project ProjectID) (Project, error)
	CreateRelease(ctx context.Context, build Build) (Release, error)
	Promote(ctx context.Context, release Release) (url string, err error)
	DeleteOldReleases(ctx context.Context, app AppID, keep int) error
	ListResources(ctx context.Context, app AppID) ([]resource.Resource, error)
	DestroyApp(ctx context.Context, app AppID) error
}

type Definition struct {
	Computes []Compute
	Open     func(ctx context.Context, options json.RawMessage) (Provider, error)
}

type Build struct {
	App        AppID
	Compute    Compute
	Repository Repository
	Release    string
	Dir        string
	Variables  map[string]string
	Domains    []string
}

type Release struct {
	App AppID
	ID  string
}
