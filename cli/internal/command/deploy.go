package command

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/deploy"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/repository"
	"github.com/ocelhq/ocel/pkg/progress"
)

func newDeployCmd(s *session) *cobra.Command {
	var providerID string

	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy the app in the current directory",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := project.Resolve(project.ResolveOptions{Dir: ".", Provider: providerID})
			if err != nil {
				return err
			}
			open, err := findProvider(p.Provider.ID)
			if err != nil {
				return err
			}
			return s.inRun(cmd.Context(), p.Dir, cmd.Name(), func(ctx context.Context) (fmt.Stringer, error) {
				progress.Update(ctx, "Connecting to %s", p.Provider.ID)
				provider, err := open(ctx, p.Provider.Options)
				if err != nil {
					return nil, err
				}
				return deploy.Run(ctx, deploy.Options{
					Project:    p,
					Provider:   provider,
					Repository: repository.Identify(ctx, p.Dir),
				})
			})
		},
	}

	cmd.Flags().StringVarP(&providerID, "provider", "p", "", fmt.Sprintf("where to deploy (available: %s)", availableProviders()))

	return cmd
}
