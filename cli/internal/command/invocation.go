package command

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/run"
	"github.com/ocelhq/ocel/cli/internal/telemetry"
	"github.com/ocelhq/ocel/cli/internal/terminal"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
)

type invocation struct {
	screen  *terminal.Screen
	stdout  io.Writer
	logFile string
	usage   *telemetry.Usage
}

func Execute(ctx context.Context, args []string, stdout io.Writer, screen *terminal.Screen) (exitCode int) {
	inv := &invocation{screen: screen, stdout: stdout}
	err := inv.execute(ctx, args)
	if err != nil {
		screen.Fail(err, inv.logFile)
	}
	if inv.usage != nil {
		inv.usage.Send(context.WithoutCancel(ctx), err, terminal.Code(err))
	}
	return ExitCode(err)
}

func (inv *invocation) execute(ctx context.Context, args []string) error {
	cmd := newRootCmd(inv)
	cmd.SetArgs(args)
	cmd.SetOut(inv.stdout)
	err := recoverPanic(func() error { return cmd.ExecuteContext(ctx) }, func(stack string) {
		inv.screen.Observe(progress.Event{Kind: progress.Printed, Text: stack})
	})
	if err != nil && ctx.Err() != nil && !isInterruption(err) {
		return context.Cause(ctx)
	}
	return err
}

func (inv *invocation) withTelemetry(command func(*cobra.Command) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		inv.usage = telemetry.Start(cmd.Name(), func(text string) {
			inv.screen.Observe(progress.Event{Kind: progress.Announced, Text: text})
		})
		return command(cmd)
	}
}

type providerFunc func(context.Context, provider.Provider) (fmt.Stringer, error)

func (inv *invocation) runWithProvider(cmd *cobra.Command, p project.Project, definition provider.Definition, do providerFunc) error {
	ctx, r, err := run.Start(cmd.Context(), p.Dir, cmd.Name())
	if err != nil {
		return err
	}
	inv.logFile = relativeToWorkingDir(r.LogFile)

	ctx = progress.WithObserver(ctx, func(e progress.Event) {
		r.Observe(e)
		inv.screen.Observe(e)
		inv.usage.Observe(e)
	})
	var result fmt.Stringer
	err = recoverPanic(func() (err error) {
		progress.Update(ctx, "Connecting to %s", p.Provider.ID)
		provider, err := definition.Open(ctx, p.Provider.Options)
		if err != nil {
			return err
		}
		result, err = do(ctx, provider)
		return err
	}, func(stack string) { progress.Note(ctx, "%s", stack) })
	r.End(err)
	if err != nil {
		return err
	}
	if result != nil {
		inv.screen.Result(inv.stdout, result.String())
	}
	return nil
}

func recoverPanic(do func() error, report func(stack string)) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			report(string(debug.Stack()))
			err = fmt.Errorf("panic: %v", reason)
		}
	}()
	return do()
}

func relativeToWorkingDir(path string) string {
	dir, err := os.Getwd()
	if err != nil {
		return path
	}
	relative, err := filepath.Rel(dir, path)
	if err != nil {
		return path
	}
	return relative
}
