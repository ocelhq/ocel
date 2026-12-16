package deploy

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/dotocel"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
)

const releasesToKeep = 10

type Options struct {
	Project    project.Project
	Provider   provider.Provider
	Repository provider.Repository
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
	whatIsLive := "The new release didn't go live."
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = failure.New(failure.Interrupted, "the deploy was stopped").WithHint("%s", whatIsLive).WithCause(context.Cause(ctx))
		}
	}()

	progress.Announce(ctx, "%s → %s %s", opts.Project.ID, opts.Project.Provider.ID, opts.Provider.Destination())
	progress.Update(ctx, "Looking up %s", opts.Project.ID)
	if err := refuseTakenName(ctx, opts); err != nil {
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
		whatIsLive = fmt.Sprintf("The new release of %s may be live already.", release.App)
		url, err := promote(ctx, opts.Provider, release)
		if err != nil {
			return Result{}, err
		}
		whatIsLive = fmt.Sprintf("The new release of %s is live.", release.App)
		result.Apps = append(result.Apps, LiveApp{Name: release.App.Name, URL: url})
	}

	for _, release := range releases {
		if err := cleanUp(ctx, opts.Provider, release.App); err != nil {
			if ctx.Err() != nil {
				return Result{}, err
			}
			progress.Warn(ctx, "can't delete old releases of %s: %v", release.App, err)
		}
	}
	return result, nil
}

func cleanUp(ctx context.Context, p provider.Provider, app provider.AppID) (err error) {
	ctx, end := progress.Start(ctx, "Cleaning up %s", app)
	defer end(&err)
	return p.DeleteOldReleases(ctx, app, releasesToKeep)
}

func refuseTakenName(ctx context.Context, opts Options) error {
	if !opts.Project.NameIsGuessed {
		return nil
	}
	id := opts.Project.ID
	found, err := opts.Provider.FindProject(ctx, id)
	if err != nil {
		return err
	}
	if len(found.Apps) > 0 && found.Repository != opts.Repository {
		return failure.New(failure.NameTaken, "%s is already deployed from %s", id, found.Repository).
			WithHint("set \"name\" in ocel.json: a new name to deploy separately, or %q to replace it", id.Name)
	}
	return nil
}

func buildApp(ctx context.Context, opts Options, app project.App) (_ provider.Build, err error) {
	ctx, end := progress.Start(ctx, "Building %s", app.ID)
	defer end(&err)
	progress.Note(ctx, "compute: %s", app.Compute)
	progress.Note(ctx, "framework: %s (%s)", app.Framework.Name, app.Evidence)
	variables, err := readVariables(ctx, app)
	if err != nil {
		return provider.Build{}, err
	}
	outputDir := dotocel.Output(opts.Project.Dir, app.ID.Name)
	release := newReleaseID()
	if err := build.Run(ctx, app.Builder, build.App{Dir: app.Dir, Entrypoint: app.Entrypoint, Release: release, Variables: variables}, outputDir); err != nil {
		return provider.Build{}, err
	}
	return provider.Build{App: app.ID, Compute: app.Compute, Repository: opts.Repository, Release: release, Variables: variables, Domains: app.Domains, Dir: outputDir}, nil
}

func readVariables(ctx context.Context, app project.App) (map[string]string, error) {
	if app.Framework.Variables == nil {
		return nil, nil
	}
	variables, err := app.Framework.Variables(ctx, app.Dir, app.ID.Project.Environment)
	if err != nil {
		return nil, err
	}
	var empty []string
	for name, value := range variables {
		if value == "" {
			empty = append(empty, name)
		}
	}
	if len(empty) > 0 {
		slices.Sort(empty)
		return nil, failure.New(failure.VariablesRefused, "%s has empty environment variables: %s", app.ID, strings.Join(empty, ", ")).
			WithHint("Set these variables or remove them from the app's .env files.")
	}
	return variables, nil
}

func newReleaseID() string {
	return time.Now().UTC().Format("20060102-150405") + "-" + strings.ToLower(rand.Text()[:4])
}

func createRelease(ctx context.Context, p provider.Provider, built provider.Build) (_ provider.Release, err error) {
	ctx, end := progress.Start(ctx, "Releasing %s", built.App)
	defer end(&err)
	return p.CreateRelease(ctx, built)
}

func promote(ctx context.Context, p provider.Provider, release provider.Release) (url string, err error) {
	ctx, end := progress.Start(ctx, "Promoting %s", release.App)
	defer end(&err)
	return p.Promote(ctx, release)
}
