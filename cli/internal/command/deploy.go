package command

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/deploy"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/repository"
)

func newDeployCmd() *cobra.Command {
	var providerID string

	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy the app in the current directory",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, log := cmd.Context(), cmd.ErrOrStderr()

			p, err := project.Resolve(project.ResolveOptions{Dir: ".", Provider: providerID})
			if err != nil {
				return err
			}
			provider, err := openProvider(ctx, p.Provider, func(message string) { fmt.Fprintln(log, message) })
			if err != nil {
				return err
			}
			return deploy.Run(ctx, deploy.Options{
				Project:    p,
				Provider:   provider,
				Repository: repository.Identify(ctx, p.Dir),
				Log:        log,
				OnLive: func(app, url string) {
					fmt.Fprintf(log, "%s is live\n", app)
					fmt.Fprintln(cmd.OutOrStdout(), url)
				},
			})
		},
	}

	cmd.Flags().StringVarP(&providerID, "provider", "p", "", fmt.Sprintf("where to deploy (available: %s)", availableProviders()))

	return cmd
}
