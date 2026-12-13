package deploy

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/provider"
)

const (
	environment    = "production"
	releasesToKeep = 10
)

type Options struct {
	Project    project.Project
	Provider   provider.Provider
	Repository string
	Log        io.Writer
	OnLive     func(app, url string)
}

func Run(ctx context.Context, opts Options) error {
	if err := refuseTakenNames(ctx, opts); err != nil {
		return err
	}

	var builds []provider.Build
	for _, app := range opts.Project.Apps {
		built, err := buildApp(ctx, opts, app)
		if err != nil {
			return fmt.Errorf("build %s: %w", app.Name, err)
		}
		builds = append(builds, built)
	}

	var releases []provider.Release
	for _, built := range builds {
		fmt.Fprintf(opts.Log, "Releasing %s\n", built.App.Name)
		release, err := opts.Provider.CreateRelease(ctx, built)
		if err != nil {
			return fmt.Errorf("release %s: %w", built.App.Name, err)
		}
		releases = append(releases, release)
	}

	for _, release := range releases {
		url, err := opts.Provider.Promote(ctx, release)
		if err != nil {
			return fmt.Errorf("promote %s: %w", release.App.Name, err)
		}
		opts.OnLive(release.App.Name, url)
	}

	for _, release := range releases {
		if err := opts.Provider.DeleteOldReleases(ctx, release.App, releasesToKeep); err != nil {
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			fmt.Fprintf(opts.Log, "Warning: can't delete old releases of %s: %v\n", release.App.Name, err)
		}
	}
	return nil
}

func refuseTakenNames(ctx context.Context, opts Options) error {
	for _, app := range opts.Project.Apps {
		if !app.NameIsGuessed {
			continue
		}
		repository, exists, err := opts.Provider.FindRepository(ctx, appID(app))
		if err != nil {
			return fmt.Errorf("look up %s: %w", app.Name, err)
		}
		if exists && repository != opts.Repository {
			return clierror.New(clierror.NameTaken, "an app named %s is already deployed from another repository (%s)", app.Name, repository).
				WithHint("set \"name\" in ocel.json: a new name to deploy separately, or %q to replace it", app.Name)
		}
	}
	return nil
}

func buildApp(ctx context.Context, opts Options, app project.App) (provider.Build, error) {
	fmt.Fprintf(opts.Log, "Building %s: %s (%s)\n", app.Name, app.Framework.Name, app.Evidence)
	outputDir := filepath.Join(opts.Project.Dir, ".ocel", "output", app.Name)
	if err := build.Run(ctx, app.Framework.Builder, app.Dir, app.Entrypoint, outputDir, opts.Log); err != nil {
		return provider.Build{}, err
	}
	return provider.Build{App: appID(app), Repository: opts.Repository, Dir: outputDir}, nil
}

func appID(app project.App) provider.AppID {
	return provider.AppID{Name: app.Name, Environment: environment}
}
