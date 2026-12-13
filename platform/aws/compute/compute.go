package compute

import (
	"context"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

type Functions interface {
	FindRepository(ctx context.Context, app provider.AppID) (repository string, exists bool, err error)
	CreateRelease(ctx context.Context, p Package) (id string, err error)
	Promote(ctx context.Context, app provider.AppID, id string) (url string, err error)
	DeleteOldReleases(ctx context.Context, app provider.AppID, keep int) error
	ListResources(ctx context.Context, app provider.AppID) ([]resource.Resource, error)
	Delete(ctx context.Context, app provider.AppID) error
	LogGroups(app provider.AppID) []string
}

type Package struct {
	Build    provider.Build
	Function buildoutput.Function
	RoleARN  string
	Tags     map[string]string
}
