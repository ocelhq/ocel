package command

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/deploy"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/repository"
	"github.com/ocelhq/ocel/pkg/provider"
)

func newDeployCmd(s *session) *cobra.Command {
	var providerID string

	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy the project in the current directory",
		Args:  noArgs,
		RunE: s.count(func(cmd *cobra.Command) error {
			p, err := project.Identify(project.Options{Dir: ".", Provider: providerID})
			if err != nil {
				return err
			}
			definition, err := findProvider(p.Provider.ID)
			if err != nil {
				return err
			}
			s.counted.Provider = p.Provider.ID
			err = p.ChooseBuilders(definition.Computes)
			s.counted.Framework = string(p.Apps[0].Framework.ID)
			if err != nil {
				return err
			}
			return s.inRun(cmd, p, definition, func(ctx context.Context, provider provider.Provider) (fmt.Stringer, error) {
				return deploy.Run(ctx, deploy.Options{
					Project:    p,
					Provider:   provider,
					Repository: repository.Identify(ctx, p.Dir),
				})
			})
		}),
	}

	addProviderFlag(cmd, &providerID, "where to deploy")

	return cmd
}
