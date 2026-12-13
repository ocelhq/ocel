package command

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/clierror"
)

func Execute(ctx context.Context) error {
	err := newRootCmd().ExecuteContext(ctx)
	if err != nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "ocel",
		Short:         "Deploy apps to your own infrastructure",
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
	cmd.CompletionOptions.HiddenDefaultCmd = true
	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return invalidUsage(cmd, "%v", err)
	})

	cmd.AddCommand(newDeployCmd())

	return cmd
}

func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return invalidUsage(cmd, "unexpected argument %q", args[0])
	}
	return nil
}

func invalidUsage(cmd *cobra.Command, format string, args ...any) error {
	return clierror.New(clierror.InvalidUsage, format, args...).WithHint("run %s --help", cmd.CommandPath())
}
