package command

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/destroy"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/repository"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

func newDestroyCmd(s *session) *cobra.Command {
	var providerID string
	var yes bool

	cmd := &cobra.Command{
		Use:   "destroy",
		Short: "Permanently destroy the app in the current directory",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := project.Identify(project.Options{Dir: ".", Provider: providerID})
			if err != nil {
				return err
			}
			definition, err := findProvider(p.Provider.ID)
			if err != nil {
				return err
			}
			confirm := func(ctx context.Context, app string, resources []resource.Resource) error {
				if yes {
					return nil
				}
				return s.screen.ConfirmDestroy(ctx, cmd.InOrStdin(), app, resources)
			}
			return s.inRun(cmd, p, definition, func(ctx context.Context, provider provider.Provider) (fmt.Stringer, error) {
				return nil, destroy.Run(ctx, destroy.Options{
					Project:    p,
					Provider:   provider,
					Repository: repository.Identify(ctx, p.Dir),
					Confirm:    confirm,
				})
			})
		},
	}

	addProviderFlag(cmd, &providerID, "where the app is deployed")
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask for confirmation")

	return cmd
}
