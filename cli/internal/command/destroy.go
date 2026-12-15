package command

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/ocelhq/ocel/cli/internal/agentenv"
	"github.com/ocelhq/ocel/cli/internal/destroy"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/repository"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

func newDestroyCmd(inv *invocation) *cobra.Command {
	var providerID string
	var yes bool

	cmd := &cobra.Command{
		Use:   "destroy",
		Short: "Permanently destroy the project in the current directory",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := project.Identify(project.Options{Dir: ".", Provider: providerID})
			if err != nil {
				return err
			}
			definition, err := findProvider(p.Provider.ID)
			if err != nil {
				return err
			}
			inv.usage.Project = &p
			confirm := func(ctx context.Context, id provider.ProjectID, resources []resource.Resource) error {
				if agent, _ := agentenv.Detect(os.Getenv); agent != "" {
					return inv.screen.RefuseDestroyByAgent(id, resources)
				}
				if yes {
					return nil
				}
				return inv.screen.ConfirmDestroy(ctx, cmd.InOrStdin(), id, resources)
			}
			return inv.runWithProvider(cmd, p, definition, func(ctx context.Context, provider provider.Provider) (fmt.Stringer, error) {
				return nil, destroy.Run(ctx, destroy.Options{
					Project:    p,
					Provider:   provider,
					Repository: repository.Identify(ctx, p.Dir),
					Confirm:    confirm,
				})
			})
		},
	}

	addProviderFlag(cmd, &providerID, "where the project is deployed")
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask for confirmation")

	return cmd
}
