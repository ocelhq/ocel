package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/project"
)

var ErrNotImplemented = errors.New("deploy is not implemented yet")

func Run(ctx context.Context, opts Options) error {
	if err := opts.validate(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	for _, app := range opts.Project.Apps {
		opts.report(fmt.Sprintf("Building %s: %s (%s)", app.Name, app.Framework.Name, app.Evidence))
		if err := buildApp(ctx, opts.Project, app, opts.BuildLog); err != nil {
			return fmt.Errorf("build %s: %w", app.Name, err)
		}
	}

	opts.report(fmt.Sprintf("Deploying to %s", opts.Project.Provider.ID))

	return ErrNotImplemented
}

func buildApp(ctx context.Context, p project.Project, app project.App, log io.Writer) error {
	return build.Run(ctx, app.Framework.Builder, build.Input{
		AppDir:     app.Dir,
		OutputDir:  filepath.Join(p.Dir, ".ocel", "output", app.Name),
		Entrypoint: app.Entrypoint,
		Log:        log,
	})
}
