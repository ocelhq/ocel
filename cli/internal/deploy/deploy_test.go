package deploy

import (
	"context"
	"errors"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/project"
)

func awsProject(dir string) project.Project {
	return project.Project{
		Dir:      dir,
		Provider: &project.Provider{ID: project.ProviderIDAWS},
	}
}

func TestRunStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := Run(ctx, Options{Project: awsProject(t.TempDir())})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() = %v, want context.Canceled", err)
	}
}

func TestRunWithoutProgress(t *testing.T) {
	err := Run(t.Context(), Options{Project: awsProject(t.TempDir())})
	if !errors.Is(err, ErrNotImplemented) {
		t.Fatalf("Run() = %v, want ErrNotImplemented", err)
	}
}

func TestRunRequiresProvider(t *testing.T) {
	err := Run(t.Context(), Options{Project: project.Project{Dir: t.TempDir()}})
	if !errors.Is(err, ErrNoProvider) {
		t.Fatalf("Run() = %v, want ErrNoProvider", err)
	}
}
