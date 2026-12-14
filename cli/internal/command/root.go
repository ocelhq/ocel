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
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/version"
)

type session struct {
	screen  *terminal.Screen
	stdout  io.Writer
	logFile string
	counted *telemetry.Command
}

func Execute(ctx context.Context, args []string, stdout io.Writer, screen *terminal.Screen) (exitCode int) {
	s := &session{screen: screen, stdout: stdout}
	err := s.execute(ctx, args)
	if err != nil {
		screen.Fail(err, s.logFile)
	}
	if s.counted != nil {
		s.counted.End(context.WithoutCancel(ctx), err, terminal.Code(err))
	}
	return ExitCode(err)
}

func (s *session) execute(ctx context.Context, args []string) error {
	cmd := newRootCmd(s)
	cmd.SetArgs(args)
	cmd.SetOut(s.stdout)
	err := catchPanic(func() error { return cmd.ExecuteContext(ctx) }, func(stack string) {
		s.screen.Observe(progress.Event{Kind: progress.Printed, Text: stack})
	})
	if err != nil && ctx.Err() != nil && !isInterruption(err) {
		return context.Cause(ctx)
	}
	return err
}

func newRootCmd(s *session) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "ocel",
		Short:         "Deploy apps to your own infrastructure",
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return invalidUsage(cmd, "unknown command %q", args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	cmd.SetVersionTemplate("ocel {{.Version}}\n")
	cmd.CompletionOptions.HiddenDefaultCmd = true
	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return invalidUsage(cmd, "%v", err)
	})
	cmd.PersistentFlags().BoolVar(&s.screen.Verbose, "verbose", false, "show every step and what builds print")

	cmd.AddCommand(newDeployCmd(s), newDestroyCmd(s))

	return cmd
}

func (s *session) count(run func(*cobra.Command) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		s.counted = telemetry.Begin(cmd.Name(), func(text string) {
			s.screen.Observe(progress.Event{Kind: progress.Announced, Text: text})
		})
		return run(cmd)
	}
}

func (s *session) inRun(cmd *cobra.Command, p project.Project, definition provider.Definition, work func(context.Context, provider.Provider) (fmt.Stringer, error)) error {
	ctx, r, err := run.Start(cmd.Context(), p.Dir, cmd.Name())
	if err != nil {
		return err
	}
	s.logFile = relativeToHere(r.LogFile)

	ctx = progress.WithObserver(ctx, func(e progress.Event) {
		r.Observe(e)
		s.screen.Observe(e)
		s.counted.Observe(e)
	})
	var result fmt.Stringer
	err = catchPanic(func() (err error) {
		progress.Update(ctx, "Connecting to %s", p.Provider.ID)
		provider, err := definition.Open(ctx, p.Provider.Options)
		if err != nil {
			return err
		}
		result, err = work(ctx, provider)
		return err
	}, func(stack string) { progress.Note(ctx, "%s", stack) })
	r.End(err)
	if err != nil {
		return err
	}
	if result != nil {
		s.screen.Result(s.stdout, result.String())
	}
	return nil
}

func catchPanic(work func() error, report func(stack string)) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			report(string(debug.Stack()))
			err = fmt.Errorf("panic: %v", reason)
		}
	}()
	return work()
}

func relativeToHere(path string) string {
	here, err := os.Getwd()
	if err != nil {
		return path
	}
	relative, err := filepath.Rel(here, path)
	if err != nil {
		return path
	}
	return relative
}

func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return invalidUsage(cmd, "unexpected argument %q", args[0])
	}
	return nil
}

func invalidUsage(cmd *cobra.Command, format string, args ...any) error {
	return failure.New(failure.InvalidUsage, format, args...).WithHint("run %s --help", cmd.CommandPath())
}
