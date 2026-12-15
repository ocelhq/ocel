package compute

import (
	"context"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

type Service interface {
	Exists(ctx context.Context, app provider.AppID) (bool, error)
	CreateRelease(ctx context.Context, p Package) (id string, err error)
	EdgeReleases(ctx context.Context, app provider.AppID) (map[string]EdgeRelease, error)
	Promote(ctx context.Context, app provider.AppID, id string) (url string, err error)
	DeleteOldReleases(ctx context.Context, app provider.AppID, keep int, behindEdge bool) error
	ListResources(ctx context.Context, app provider.AppID) ([]resource.Resource, error)
	Delete(ctx context.Context, app provider.AppID) error
	LogGroups(app provider.AppID) []string
}

type Package struct {
	Build       provider.Build
	Function    buildoutput.Function
	RoleARN     string
	Tags        map[string]string
	Environment map[string]string
	Edge        string
	OpenEdge    bool
}

type EdgeRelease struct {
	Host   string `json:"host"`
	Secret string `json:"secret,omitempty"`
	Open   bool   `json:"open,omitempty"`
}

const (
	MostEdgeReleases = 9

	shortestTimeout = 30
	longestTimeout  = 900
)

func (p Package) Timeout() int {
	return min(max(p.Function.MaxDuration, shortestTimeout), longestTimeout)
}
