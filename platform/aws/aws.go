package aws

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/dns"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/certificate"
	"github.com/ocelhq/ocel/platform/aws/cloudfront"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/compute/eventfunction"
	"github.com/ocelhq/ocel/platform/aws/compute/webfunction"
	"github.com/ocelhq/ocel/platform/aws/domain"
	"github.com/ocelhq/ocel/platform/aws/naming"
	"github.com/ocelhq/ocel/platform/aws/role"
)

const (
	webKind   = "web"
	eventKind = "event"
)

var (
	kinds = []string{webKind, eventKind}

	maxVariableKilobytes = map[string]int{webKind: webfunction.MaxVariableKilobytes, eventKind: eventfunction.MaxVariableKilobytes}
)

var Definition = provider.Definition{Computes: []provider.Compute{provider.Serverless}, Open: Open}

type Provider struct {
	account    account.Account
	preference preference
	roles      *role.Roles
	services   map[string]compute.Service
	edges      *cloudfront.Edges
	bucket     *account.Bucket
	created    map[provider.AppID]created

	domains *domain.Domains
}

type created struct {
	kind string
	edge *edge
}

var _ provider.Provider = (*Provider)(nil)

func Open(ctx context.Context, options json.RawMessage) (provider.Provider, error) {
	if err := refuseOptions(options); err != nil {
		return nil, err
	}
	preference, err := readPreference(os.Getenv(preferenceVariable))
	if err != nil {
		return nil, err
	}
	a, err := account.Open(ctx)
	if err != nil {
		return nil, err
	}

	bucket := a.Bucket()
	edges := cloudfront.New(a, bucket)
	return &Provider{
		account:    a,
		preference: preference,
		roles:      role.New(a),
		services: map[string]compute.Service{
			webKind:   webfunction.New(a, bucket),
			eventKind: eventfunction.New(a, bucket),
		},
		edges:   edges,
		bucket:  bucket,
		created: map[provider.AppID]created{},

		domains: domain.New(a.Config, certificate.New(a.Config), edges, dns.Public),
	}, nil
}

func refuseOptions(options json.RawMessage) error {
	if len(options) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(options))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&struct{}{}); err != nil {
		return failure.New(failure.InvalidConfig, "the aws provider takes no options").WithHint("write \"provider\": \"aws\" in ocel.json").WithCause(err)
	}
	return nil
}

func (p *Provider) Destination() string {
	return p.account.ShortID() + ", " + p.account.Region
}

func (p *Provider) FindProject(ctx context.Context, project provider.ProjectID) (provider.Project, error) {
	return p.roles.FindProject(ctx, project)
}

func (p *Provider) CreateRelease(ctx context.Context, build provider.Build) (provider.Release, error) {
	kind, err := p.chooseKind(ctx, build)
	if err != nil {
		return provider.Release{}, err
	}
	if err := compute.CheckVariables(build, maxVariableKilobytes[kind]); err != nil {
		return provider.Release{}, err
	}
	output, err := buildoutput.Read(build.Dir)
	if err != nil {
		return provider.Release{}, err
	}

	pkg := compute.Package{Build: build, Function: output.Function, Tags: naming.Tags(build.App, build.Repository)}
	access := role.Access{LogGroups: p.logGroups(build.App)}
	if err := p.domains.Check(ctx, build.Domains); err != nil {
		return provider.Release{}, err
	}
	if pkg.RoleARN, err = p.roles.Claim(ctx, build.App, pkg.Tags); err != nil {
		return provider.Release{}, err
	}
	var behind *edge
	if output.Edge != nil || len(build.Domains) > 0 {
		behind, err = p.prepareEdge(ctx, build, output, pkg)
		if err != nil {
			return provider.Release{}, err
		}
		pkg.Edge, pkg.OpenEdge = behind.distribution.ARN, output.Edge == nil
		if output.Edge != nil {
			pkg.Environment = behind.environment
			access.Files = &behind.files
		}
	}
	if err := p.roles.Grant(ctx, build.App, access); err != nil {
		return provider.Release{}, err
	}
	id, err := p.services[kind].CreateRelease(ctx, pkg)
	if err != nil {
		return provider.Release{}, err
	}
	p.created[build.App] = created{kind: kind, edge: behind}
	return provider.Release{App: build.App, ID: kind + "/" + id}, nil
}

func (p *Provider) Promote(ctx context.Context, release provider.Release) (string, error) {
	kind, id, _ := strings.Cut(release.ID, "/")
	service, ok := p.services[kind]
	if !ok {
		return "", fmt.Errorf("%q is not a release on AWS", release.ID)
	}
	if behind := p.created[release.App].edge; behind != nil {
		return p.promoteEdge(ctx, service, release.App, behind)
	}
	return service.Promote(ctx, release.App, id)
}

func (p *Provider) DeleteOldReleases(ctx context.Context, app provider.AppID, keep int) error {
	live, ok := p.created[app]
	for kind, service := range p.services {
		exists, err := service.Exists(ctx, app)
		if err != nil {
			return err
		}
		switch {
		case !exists:
		case ok && kind != live.kind:
			err = service.Delete(ctx, app)
		default:
			err = service.DeleteOldReleases(ctx, app, keep, live.edge != nil)
		}
		if err != nil {
			return err
		}
	}
	if live.edge == nil {
		return p.deleteEdge(ctx, app)
	}
	return p.deleteOldFiles(ctx, p.services[live.kind], app)
}

func (p *Provider) ListResources(ctx context.Context, app provider.AppID) ([]resource.Resource, error) {
	resources, err := p.listEdgeResources(ctx, app)
	if err != nil {
		return nil, err
	}
	for _, kind := range kinds {
		found, err := p.services[kind].ListResources(ctx, app)
		if err != nil {
			return nil, err
		}
		resources = append(resources, found...)
	}
	roles, err := p.roles.ListResources(ctx, app)
	return append(resources, roles...), err
}

func (p *Provider) DestroyApp(ctx context.Context, app provider.AppID) error {
	if err := p.deleteEdge(ctx, app); err != nil {
		return err
	}
	for _, kind := range kinds {
		if err := p.services[kind].Delete(ctx, app); err != nil {
			return err
		}
	}
	return p.roles.Delete(ctx, app)
}

func (p *Provider) logGroups(app provider.AppID) []string {
	var groups []string
	for _, kind := range kinds {
		groups = append(groups, p.services[kind].LogGroups(app)...)
	}
	return groups
}
