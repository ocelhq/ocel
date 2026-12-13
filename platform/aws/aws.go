package aws

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/compute/eventfunction"
	"github.com/ocelhq/ocel/platform/aws/compute/webfunction"
	"github.com/ocelhq/ocel/platform/aws/naming"
	"github.com/ocelhq/ocel/platform/aws/role"
)

const (
	webKind   = "web"
	eventKind = "event"
)

type Provider struct {
	account    account.Account
	preference preference
	roles      *role.Roles
	functions  map[string]compute.Functions
	promoted   map[provider.AppID]string
}

var (
	_ provider.Provider = (*Provider)(nil)
	_ provider.Open     = Open
)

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
	return &Provider{
		account:    a,
		preference: preference,
		roles:      role.New(a),
		functions: map[string]compute.Functions{
			webKind:   webfunction.New(a, bucket),
			eventKind: eventfunction.New(a, bucket),
		},
		promoted: map[provider.AppID]string{},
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

func (p *Provider) FindRepository(ctx context.Context, app provider.AppID) (string, bool, error) {
	for _, kind := range []string{webKind, eventKind} {
		repository, exists, err := p.functions[kind].FindRepository(ctx, app)
		if err != nil || exists {
			return repository, exists, err
		}
	}
	return p.roles.FindRepository(ctx, naming.Role(app, p.account.Region))
}

func (p *Provider) CreateRelease(ctx context.Context, build provider.Build) (provider.Release, error) {
	function, err := buildoutput.Read(build.Dir)
	if err != nil {
		return provider.Release{}, err
	}
	kind, err := p.chooseKind(ctx, build.App)
	if err != nil {
		return provider.Release{}, err
	}

	tags := naming.Tags(build.App, build.Repository)
	roleARN, err := p.roles.Ensure(ctx, naming.Role(build.App, p.account.Region), tags, p.logGroups(build.App))
	if err != nil {
		return provider.Release{}, err
	}
	id, err := p.functions[kind].CreateRelease(ctx, compute.Package{Build: build, Function: function, RoleARN: roleARN, Tags: tags})
	if err != nil {
		return provider.Release{}, err
	}
	return provider.Release{App: build.App, ID: kind + "/" + id}, nil
}

func (p *Provider) Promote(ctx context.Context, release provider.Release) (string, error) {
	kind, id, _ := strings.Cut(release.ID, "/")
	functions, ok := p.functions[kind]
	if !ok {
		return "", fmt.Errorf("%q is not a release on AWS", release.ID)
	}
	url, err := functions.Promote(ctx, release.App, id)
	if err != nil {
		return "", err
	}
	p.promoted[release.App] = kind
	return url, nil
}

func (p *Provider) DeleteOldReleases(ctx context.Context, app provider.AppID, keep int) error {
	live, ok := p.promoted[app]
	for kind, functions := range p.functions {
		_, exists, err := functions.FindRepository(ctx, app)
		if err != nil {
			return err
		}
		switch {
		case !exists:
		case ok && kind != live:
			err = functions.Delete(ctx, app)
		default:
			err = functions.DeleteOldReleases(ctx, app, keep)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *Provider) ListResources(ctx context.Context, app provider.AppID) ([]resource.Resource, error) {
	var resources []resource.Resource
	for _, kind := range []string{webKind, eventKind} {
		found, err := p.functions[kind].ListResources(ctx, app)
		if err != nil {
			return nil, err
		}
		resources = append(resources, found...)
	}
	roleName := naming.Role(app, p.account.Region)
	_, exists, err := p.roles.FindRepository(ctx, roleName)
	if exists {
		resources = append(resources, resource.New(role.Type, roleName))
	}
	return resources, err
}

func (p *Provider) DestroyApp(ctx context.Context, app provider.AppID) error {
	for _, kind := range []string{webKind, eventKind} {
		if err := p.functions[kind].Delete(ctx, app); err != nil {
			return err
		}
	}
	return p.roles.Delete(ctx, naming.Role(app, p.account.Region))
}

func (p *Provider) logGroups(app provider.AppID) []string {
	return append(p.functions[webKind].LogGroups(app), p.functions[eventKind].LogGroups(app)...)
}
