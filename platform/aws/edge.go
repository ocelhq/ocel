package aws

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/certificate"
	"github.com/ocelhq/ocel/platform/aws/cloudfront"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/domain"
	"github.com/ocelhq/ocel/platform/aws/naming"
	"github.com/ocelhq/ocel/platform/aws/role"
)

const (
	cacheFolder = "cache/"
	neverChange = "public, max-age=31536000, immutable"
)

type edge struct {
	release      string
	distribution cloudfront.Distribution
	settings     buildoutput.Edge
	timeout      int
	environment  map[string]string
	files        role.Files
	domains      *domain.Change
}

func (p *Provider) prepareEdge(ctx context.Context, build provider.Build, output buildoutput.Output, pkg compute.Package) (*edge, error) {
	var settings buildoutput.Edge
	if output.Edge != nil {
		settings = *output.Edge
	}
	files, err := releaseFiles(build, output, settings)
	if err != nil {
		return nil, err
	}
	if err := p.domains.Request(ctx, naming.Edge(build.App, p.account.Region), build.Domains, pkg.Tags); err != nil {
		return nil, err
	}
	if err := p.bucket.UploadFiles(ctx, files); err != nil {
		return nil, err
	}
	distribution, err := p.edges.Ensure(ctx, build.App, pkg.Tags)
	if err != nil {
		return nil, err
	}
	domains, err := p.domains.Prepare(ctx, p.edgeOf(build.App, distribution), build.Domains, pkg.Tags)
	if err != nil {
		return nil, err
	}
	folder := naming.UploadPrefix(build.App)
	return &edge{
		release:      build.Release,
		distribution: distribution,
		domains:      domains,
		settings:     settings,
		timeout:      pkg.Timeout(),
		environment: map[string]string{
			"OCEL_BUCKET":       p.bucket.Name,
			"OCEL_APP_FOLDER":   folder,
			"OCEL_RELEASE":      build.Release,
			"OCEL_DISTRIBUTION": distribution.ID,
		},
		files: role.Files{Bucket: p.bucket.Name, Prefix: folder, DistributionARN: distribution.ARN},
	}, nil
}

func releaseFiles(build provider.Build, output buildoutput.Output, settings buildoutput.Edge) ([]account.File, error) {
	folder := naming.ReleasesPrefix(build.App) + build.Release + "/"
	var files []account.File
	for _, static := range output.Static {
		file := account.File{
			Key:         folder + account.StaticFolder + static.Path,
			Path:        filepath.Join(buildoutput.StaticDir(build.Dir), filepath.FromSlash(static.Path)),
			ContentType: static.ContentType,
		}
		if slices.ContainsFunc(settings.Immutable, func(folder string) bool { return strings.HasPrefix("/"+static.Path, folder) }) {
			file.CacheControl = neverChange
		}
		files = append(files, file)
	}
	cache := buildoutput.CacheDir(build.Dir)
	if _, err := os.Stat(cache); errors.Is(err, fs.ErrNotExist) {
		return files, nil
	}
	err := filepath.WalkDir(cache, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(cache, path)
		files = append(files, account.File{Key: folder + cacheFolder + filepath.ToSlash(relative), Path: path})
		return err
	})
	return files, err
}

func (p *Provider) promoteEdge(ctx context.Context, service compute.Service, app provider.AppID, behind *edge) (string, error) {
	releases, err := service.EdgeReleases(ctx, app)
	if err != nil {
		return "", err
	}
	err = p.edges.Promote(ctx, app, behind.distribution, cloudfront.Release{
		ID:       behind.release,
		Releases: releases,
		Timeout:  behind.timeout,
		Edge:     behind.settings,
		Domains:  behind.domains.List,
	})
	if err != nil {
		return "", err
	}
	url := behind.distribution.URL
	if len(behind.domains.List) > 0 {
		url = "https://" + behind.domains.List[0]
	}
	return url, p.domains.Retire(ctx, p.edgeOf(app, behind.distribution), behind.domains)
}

func (p *Provider) edgeOf(app provider.AppID, distribution cloudfront.Distribution) domain.Edge {
	name := naming.Edge(app, p.account.Region)
	return domain.Edge{Name: name, Owner: name + " in " + p.account.ID, Distribution: distribution}
}

func (p *Provider) deleteOldFiles(ctx context.Context, service compute.Service, app provider.AppID) error {
	kept, err := service.EdgeReleases(ctx, app)
	if err != nil {
		return err
	}
	prefix := naming.ReleasesPrefix(app)
	releases, err := p.bucket.ListFolders(ctx, prefix)
	if err != nil {
		return err
	}
	for _, release := range releases {
		if _, ok := kept[release]; ok {
			continue
		}
		if err := p.bucket.DeleteAll(ctx, prefix+release+"/"); err != nil {
			return err
		}
	}
	return nil
}

func (p *Provider) listEdgeResources(ctx context.Context, app provider.AppID) ([]resource.Resource, error) {
	found, err := p.findEdge(ctx, app)
	if err != nil || !found.exists() {
		return nil, err
	}
	var resources []resource.Resource
	if found.found || len(found.files) > 0 {
		if resources, err = p.edges.ListResources(ctx, app); err != nil {
			return nil, err
		}
	}
	if len(found.owned) > 0 {
		held, err := p.domains.Resources(ctx, p.edgeOf(app, found.distribution))
		if err != nil {
			return nil, err
		}
		resources = append(resources, held...)
	}
	return append(resources, found.files...), nil
}

type foundEdge struct {
	distribution cloudfront.Distribution
	found        bool
	files        []resource.Resource
	owned        []certificate.Certificate
}

func (f foundEdge) exists() bool { return f.found || len(f.files) > 0 || len(f.owned) > 0 }

func (p *Provider) findEdge(ctx context.Context, app provider.AppID) (foundEdge, error) {
	var found foundEdge
	var err error
	if found.files, err = p.bucket.ListUploads(ctx, naming.ReleasesPrefix(app)); err != nil {
		return found, err
	}
	if len(found.files) > 0 {
		if found.distribution, found.found, err = p.edges.Find(ctx, app); err != nil {
			return found, err
		}
	}
	if found.owned, err = p.domains.Owned(ctx, p.edgeOf(app, found.distribution)); err != nil {
		return found, err
	}
	if len(found.files) == 0 && len(found.owned) > 0 {
		found.distribution, found.found, err = p.edges.Find(ctx, app)
	}
	return found, err
}

func (p *Provider) deleteEdge(ctx context.Context, app provider.AppID) error {
	found, err := p.findEdge(ctx, app)
	if err != nil || !found.exists() {
		return err
	}
	if err := p.edges.Delete(ctx, app); err != nil {
		return err
	}
	if err := p.domains.Destroy(ctx, p.edgeOf(app, found.distribution)); err != nil {
		return err
	}
	if err := p.bucket.DeleteAll(ctx, naming.ReleasesPrefix(app)); err != nil {
		return err
	}
	return p.bucket.DeleteAll(ctx, naming.SharedFilesPrefix(app))
}
