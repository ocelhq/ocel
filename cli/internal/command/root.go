package command

import (
	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/telemetry"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/version"
)

func newRootCmd(inv *invocation) *cobra.Command {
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
	cmd.PersistentFlags().BoolVar(&inv.screen.Verbose, "verbose", false, "show every step and what builds print")

	cmd.PersistentPreRun = func(cmd *cobra.Command, _ []string) {
		inv.command = cmd
		if isRecorded(cmd) {
			telemetry.ShowNoticeOnce(inv.announce)
		}
	}

	cmd.AddCommand(newDeployCmd(inv), newDestroyCmd(inv), newFlushTelemetryCmd())

	return cmd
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
