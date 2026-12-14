package command

import (
	"cmp"
	"context"
	"errors"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/ocelhq/ocel/cli/internal/telemetry"
	"github.com/ocelhq/ocel/cli/internal/terminal"
	"github.com/ocelhq/ocel/pkg/progress"
)

func newFlushTelemetryCmd() *cobra.Command {
	return &cobra.Command{
		Use:    telemetry.FlushCommand,
		Hidden: true,
		Args:   noArgs,
		Run:    func(cmd *cobra.Command, _ []string) { telemetry.Flush(cmd.Context()) },
	}
}

func isRecorded(cmd *cobra.Command) bool {
	switch cmd.Name() {
	case telemetry.FlushCommand, cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
		return false
	}
	return true
}

func (inv *invocation) announce(text string) {
	inv.screen.Observe(progress.Event{Kind: progress.Announced, Text: text})
}

func (inv *invocation) recordUsage(ctx context.Context, err error) {
	if inv.command == nil || !isRecorded(inv.command) {
		return
	}
	var flags []string
	inv.command.Flags().Visit(func(flag *pflag.Flag) { flags = append(flags, flag.Name) })

	usage := telemetry.Command{
		Name:       nameCommand(inv.command),
		Flags:      flags,
		IsTerminal: isTerminal(inv.stdout),
		ExitCode:   ExitCode(err),
	}
	if err != nil {
		usage.ErrorCode = cmp.Or(string(terminal.Code(err)), "unexpected")
	}
	var crash *panicError
	if errors.As(err, &crash) {
		usage.PanicFunction = crash.function
	}
	inv.usage.Record(ctx, usage, inv.announce)
}

func nameCommand(cmd *cobra.Command) string {
	if !cmd.HasParent() {
		return "help"
	}
	return strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
}

func isTerminal(stdout any) bool {
	file, ok := stdout.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}
