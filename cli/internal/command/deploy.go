package command

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/deploy"
	"github.com/ocelhq/ocel/cli/internal/project"
)

func newDeployCmd() *cobra.Command {
	var provider string

	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy the app in the current directory",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := project.Resolve(project.ResolveOptions{
				Dir:      ".",
				Provider: project.ProviderID(provider),
			})
			if err != nil {
				return err
			}

			return deploy.Run(cmd.Context(), deploy.Options{
				Project:  p,
				Progress: func(e deploy.Event) { cmd.PrintErrln(e.Message) },
				BuildLog: cmd.ErrOrStderr(),
			})
		},
	}

	cmd.Flags().StringVarP(&provider, "provider", "p", "",
		fmt.Sprintf("where to deploy (available: %s)", project.AvailableProviders()))

	return cmd
}
