package deploy

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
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
}

type Result struct {
	Apps []LiveApp
}

type LiveApp struct {
	Name string
	URL  string
}

func (r Result) String() string {
	var urls []string
	for _, app := range r.Apps {
		urls = append(urls, app.URL)
	}
	return strings.Join(urls, "\n")
}

func Run(ctx context.Context, opts Options) (_ Result, err error) {
	whatIsLive := "The release that was live still is."
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = failure.New(failure.Interrupted, "the deploy was stopped").WithHint("%s", whatIsLive).WithCause(context.Cause(ctx))
		}
	}()

	progress.Announce(ctx, "%s → %s %s", names(opts.Project.Apps), opts.Project.Provider.ID, opts.Provider.Destination())
	progress.Update(ctx, "Looking for earlier releases")
	if err := refuseTakenNames(ctx, opts); err != nil {
		return Result{}, err
	}

	var builds []provider.Build
	for _, app := range opts.Project.Apps {
		built, err := buildApp(ctx, opts, app)
		if err != nil {
			return Result{}, err
		}
		builds = append(builds, built)
	}

	var releases []provider.Release
	for _, built := range builds {
		release, err := createRelease(ctx, opts.Provider, built)
		if err != nil {
			return Result{}, err
		}
		releases = append(releases, release)
	}

	var result Result
	for _, release := range releases {
		name := release.App.Name
		whatIsLive = "The new release of " + name + " may be live already."
		url, err := promote(ctx, opts.Provider, release)
		if err != nil {
			return Result{}, err
		}
		whatIsLive = "The new release of " + name + " is live."
		result.Apps = append(result.Apps, LiveApp{Name: name, URL: url})
	}

	progress.Update(ctx, "Deleting old releases")
	for _, release := range releases {
		if err := opts.Provider.DeleteOldReleases(ctx, release.App, releasesToKeep); err != nil {
			if ctx.Err() != nil {
				return Result{}, err
			}
			progress.Warn(ctx, "can't delete old releases of %s: %v", release.App.Name, err)
		}
	}
	return result, nil
}

func refuseTakenNames(ctx context.Context, opts Options) error {
	for _, app := range opts.Project.Apps {
		if !app.NameIsGuessed {
			continue
		}
		repository, exists, err := opts.Provider.FindRepository(ctx, appID(app))
		if err != nil {
			return err
		}
		if exists && repository != opts.Repository {
			return failure.New(failure.NameTaken, "an app named %s is already deployed from another repository (%s)", app.Name, repository).
				WithHint("set \"name\" in ocel.json: a new name to deploy separately, or %q to replace it", app.Name)
		}
	}
	return nil
}

func buildApp(ctx context.Context, opts Options, app project.App) (_ provider.Build, err error) {
	ctx, end := progress.Start(ctx, "Building %s", app.Name)
	defer end(&err)
	progress.Note(ctx, "%s is %s: %s", app.Name, app.Framework.Name, app.Evidence)
	outputDir := filepath.Join(opts.Project.Dir, ".ocel", "output", app.Name)
	if err := build.Run(ctx, app.Framework.Builder, app.Dir, app.Entrypoint, outputDir); err != nil {
		return provider.Build{}, err
	}
	return provider.Build{App: appID(app), Repository: opts.Repository, Dir: outputDir}, nil
}

func createRelease(ctx context.Context, p provider.Provider, built provider.Build) (_ provider.Release, err error) {
	ctx, end := progress.Start(ctx, "Releasing %s", built.App.Name)
	defer end(&err)
	return p.CreateRelease(ctx, built)
}

func promote(ctx context.Context, p provider.Provider, release provider.Release) (url string, err error) {
	ctx, end := progress.Start(ctx, "Promoting %s", release.App.Name)
	defer end(&err)
	return p.Promote(ctx, release)
}

func appID(app project.App) provider.AppID {
	return provider.AppID{Name: app.Name, Environment: environment}
}

func names(apps []project.App) string {
	var all []string
	for _, app := range apps {
		all = append(all, app.Name)
	}
	return strings.Join(all, ", ")
}
