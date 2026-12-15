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
		Use:   "destroy [project]",
		Short: "Permanently destroy a deployed project",
		Long: `Permanently destroy a deployed project.

By default, Ocel checks that the project was deployed from this directory.
To destroy it from anywhere, pass the exact project name and --provider.`,
		Example: "  ocel destroy -p aws\n  ocel destroy my-app -p aws",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return invalidUsage(cmd, "unexpected argument %q", args[1])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := destroyProject(args, providerID)
			if err != nil {
				return err
			}
			definition, err := findProvider(p.Provider.ID)
			if err != nil {
				return err
			}
			inv.usage.Project = &p
			opts := destroy.Options{Project: p, ByName: len(args) == 1}
			opts.Confirm = func(ctx context.Context, id provider.ProjectID, resources []resource.Resource) error {
				if agent, _ := agentenv.Detect(os.Getenv); agent != "" {
					return inv.screen.RefuseDestroyByAgent(id, resources, opts.Command())
				}
				if yes {
					return nil
				}
				return inv.screen.ConfirmDestroy(ctx, cmd.InOrStdin(), id, resources)
			}
			return inv.runWithProvider(cmd, p, definition, func(ctx context.Context, provider provider.Provider) (fmt.Stringer, error) {
				opts.Provider = provider
				if !opts.ByName {
					opts.Repository = repository.Identify(ctx, p.Dir)
				}
				return nil, destroy.Run(ctx, opts)
			})
		},
	}

	addProviderFlag(cmd, &providerID, "where the project is deployed")
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask for confirmation")

	return cmd
}

func destroyProject(args []string, providerID string) (project.Project, error) {
	if len(args) == 1 {
		return project.Named(args[0], providerID)
	}
	return project.Identify(project.Options{Dir: ".", Provider: providerID})
}
