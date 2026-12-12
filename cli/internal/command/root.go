package command

import (
	"context"

	"github.com/spf13/cobra"
)

func Execute(ctx context.Context) error {
	return newRootCmd().ExecuteContext(ctx)
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "ocel <command>",
		Short:        "Ocel CLI",
		Long:         "Ocel CLI\n\nocel deploys apps to your own infrastructure",
		SilenceUsage: true,
	}

	cmd.AddCommand(newDeployCmd())

	return cmd
}
