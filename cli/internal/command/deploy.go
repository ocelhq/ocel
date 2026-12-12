package command

import (
	"errors"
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
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := project.Resolve(project.ResolveOptions{
				Dir:      ".",
				Provider: project.ProviderID(provider),
			})
			if err != nil {
				return err
			}

			err = deploy.Run(cmd.Context(), deploy.Options{
				Project:  p,
				Progress: func(e deploy.Event) { cmd.PrintErrln(e.Message) },
				BuildLog: cmd.ErrOrStderr(),
			})
			if errors.Is(err, deploy.ErrNoProvider) {
				return fmt.Errorf("%w; use --provider (available: %s)", err, project.AvailableProviders())
			}
			return err
		},
	}

	cmd.Flags().StringVarP(&provider, "provider", "p", "",
		fmt.Sprintf("where to deploy, required (available: %s)", project.AvailableProviders()))

	return cmd
}
