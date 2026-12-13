package destroy

import (
	"context"

	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

type Options struct {
	Project    project.Project
	Provider   provider.Provider
	Repository provider.Repository
	Confirm    func(ctx context.Context, project provider.ProjectID, resources []resource.Resource) error
}

func Run(ctx context.Context, opts Options) (err error) {
	whatIsLeft := "Nothing was destroyed."
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = failure.New(failure.Interrupted, "the destroy was stopped").WithHint("%s", whatIsLeft).WithCause(context.Cause(ctx))
		}
	}()

	id := opts.Project.ID
	progress.Announce(ctx, "%s on %s %s", id, opts.Project.Provider.ID, opts.Provider.Destination())
	progress.Update(ctx, "Looking up %s", id)
	found, err := opts.Provider.FindProject(ctx, id)
	if err != nil {
		return err
	}
	if len(found.Apps) == 0 {
		progress.Warn(ctx, "%s isn't deployed", id)
		return nil
	}
	if found.Repository != opts.Repository {
		return failure.New(failure.NameTaken, "%s was deployed from %s", id, found.Repository).WithHint("run ocel destroy there")
	}

	var resources []resource.Resource
	for _, app := range found.Apps {
		listed, err := opts.Provider.ListResources(ctx, app)
		if err != nil {
			return err
		}
		resources = append(resources, listed...)
	}
	if err := opts.Confirm(ctx, id, resources); err != nil {
		return err
	}
	whatIsLeft = "Run ocel destroy again to finish."
	for _, app := range found.Apps {
		if err := destroyApp(ctx, opts.Provider, app); err != nil {
			return err
		}
	}
	return nil
}

func destroyApp(ctx context.Context, p provider.Provider, app provider.AppID) (err error) {
	ctx, end := progress.Start(ctx, "Destroying %s", app)
	defer end(&err)
	return p.DestroyApp(ctx, app)
}
