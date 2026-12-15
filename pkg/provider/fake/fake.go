package fake

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

const BrokenHandler = "broken"

type app struct {
	repository provider.Repository
	nextID     int
	releases   []release
	live       string
}

type release struct {
	id       string
	response string
	domains  []string
}

type Provider struct {
	apps map[provider.AppID]*app
}

var _ provider.Provider = (*Provider)(nil)

func New() *Provider {
	return &Provider{apps: map[provider.AppID]*app{}}
}

func (p *Provider) Destination() string { return "memory" }

func (p *Provider) FindProject(_ context.Context, id provider.ProjectID) (provider.Project, error) {
	var found provider.Project
	for app, a := range p.apps {
		if app.Project == id {
			found.Repository, found.Apps = a.repository, append(found.Apps, app)
		}
	}
	slices.SortFunc(found.Apps, func(a, b provider.AppID) int { return strings.Compare(a.Name, b.Name) })
	return found, nil
}

func (p *Provider) CreateRelease(ctx context.Context, build provider.Build) (provider.Release, error) {
	if err := ctx.Err(); err != nil {
		return provider.Release{}, err
	}
	if build.Compute != provider.Serverless {
		return provider.Release{}, failure.New(failure.ComputeUnsupported, "the fake provider can't run %s", build.Compute).WithHint("it runs serverless")
	}
	output, err := buildoutput.Read(build.Dir)
	if err != nil {
		return provider.Release{}, err
	}
	response, err := os.ReadFile(filepath.Join(buildoutput.FunctionDir(build.Dir), output.Function.Handler))
	if err != nil {
		return provider.Release{}, err
	}
	if string(response) == BrokenHandler {
		return provider.Release{}, failure.New(failure.AppUnhealthy, "%s doesn't start", build.App).WithHint("the release didn't go live; fix the error above")
	}

	a := p.apps[build.App]
	if a == nil {
		a = &app{}
		progress.ReportCreated(ctx, "fake:memory:App", url(build.App))
		p.apps[build.App] = a
	}
	a.repository = build.Repository
	a.nextID++
	created := release{id: strconv.Itoa(a.nextID), response: os.Expand(string(response), func(name string) string { return build.Variables[name] }), domains: build.Domains}
	a.releases = append(a.releases, created)
	return provider.Release{App: build.App, ID: created.id}, nil
}

func (p *Provider) Promote(ctx context.Context, release provider.Release) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	a := p.apps[release.App]
	if a == nil || !a.has(release.ID) {
		return "", failure.New(failure.ReleaseNotFound, "%s has no release %s", release.App, release.ID).WithHint("deploy again")
	}
	a.live = release.ID
	return a.url(release.App), nil
}

func (p *Provider) DeleteOldReleases(ctx context.Context, id provider.AppID, keep int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a := p.apps[id]
	if a == nil {
		return nil
	}
	newest := a.releases[max(0, len(a.releases)-keep):]
	a.releases = slices.DeleteFunc(slices.Clone(a.releases), func(r release) bool {
		return r.id != a.live && !slices.ContainsFunc(newest, func(kept release) bool { return kept.id == r.id })
	})
	return nil
}

func (p *Provider) ListResources(_ context.Context, id provider.AppID) ([]resource.Resource, error) {
	if p.apps[id] == nil {
		return nil, nil
	}
	return []resource.Resource{resource.New("fake:memory:App", url(id))}, nil
}

func (p *Provider) DestroyApp(ctx context.Context, id provider.AppID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.apps[id] != nil {
		progress.ReportDeleted(ctx, "fake:memory:App", url(id))
	}
	delete(p.apps, id)
	return nil
}

func (p *Provider) Get(address string) (response string, ok bool) {
	for id, a := range p.apps {
		for _, r := range a.releases {
			if a.url(id) == address && r.id == a.live {
				return r.response, true
			}
		}
	}
	return "", false
}

func (a *app) has(id string) bool {
	return slices.ContainsFunc(a.releases, func(r release) bool { return r.id == id })
}

func (a *app) url(id provider.AppID) string {
	for _, r := range a.releases {
		if r.id == a.live && len(r.domains) > 0 {
			return "https://" + r.domains[0]
		}
	}
	return url(id)
}

func url(id provider.AppID) string {
	return "https://" + id.Project.Name + "-" + id.Project.Environment + "-" + id.Name + ".example"
}
