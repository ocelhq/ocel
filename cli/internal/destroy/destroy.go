package destroy

import (
	"context"

	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
)

type Options struct {
	Project    project.Project
	Provider   provider.Provider
	Repository string
	Confirm    func(ctx context.Context, app string, resources []string) error
}

func Run(ctx context.Context, opts Options) (err error) {
	whatIsLeft := "Nothing was destroyed."
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = failure.New(failure.Interrupted, "the destroy was stopped").WithHint("%s", whatIsLeft).WithCause(context.Cause(ctx))
		}
	}()

	for _, app := range opts.Project.Apps {
		progress.Announce(ctx, "%s on %s %s", app.Name, opts.Project.Provider.ID, opts.Provider.Destination())
		progress.Update(ctx, "Looking for what %s has there", app.Name)
		if err := refuseAnotherRepositorysApp(ctx, opts, app); err != nil {
			return err
		}
		resources, err := opts.Provider.ListResources(ctx, app.ID())
		if err != nil {
			return err
		}
		if len(resources) == 0 {
			progress.Warn(ctx, "nothing to destroy: there is no %s here", app.Name)
			continue
		}
		for _, resource := range resources {
			progress.Note(ctx, "found %s", resource)
		}
		if err := opts.Confirm(ctx, app.Name, resources); err != nil {
			return err
		}
		whatIsLeft = "Run ocel destroy again to finish."
		if err := destroyApp(ctx, opts.Provider, app); err != nil {
			return err
		}
	}
	return nil
}

func refuseAnotherRepositorysApp(ctx context.Context, opts Options, app project.App) error {
	repository, exists, err := opts.Provider.FindRepository(ctx, app.ID())
	if err != nil {
		return err
	}
	if exists && repository != opts.Repository {
		return failure.New(failure.NameTaken, "%s was deployed from another repository (%s)", app.Name, repository).
			WithHint("run ocel destroy there; if this is the same app, set \"name\" to %q in ocel.json and deploy it from here first", app.Name)
	}
	return nil
}

func destroyApp(ctx context.Context, p provider.Provider, app project.App) (err error) {
	ctx, end := progress.Start(ctx, "Destroying %s", app.Name)
	defer end(&err)
	return p.DestroyApp(ctx, app.ID())
}
