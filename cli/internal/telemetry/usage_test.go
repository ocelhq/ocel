package telemetry

import (
	"testing"

	"github.com/ocelhq/ocel/pkg/progress"
)

func TestNameWithoutValues(t *testing.T) {
	t.Run("Build failures identify the package manager.", func(t *testing.T) {
		for _, manager := range []string{"npm", "pnpm", "yarn", "bun"} {
			step := &progress.Step{Format: "%s run build", Name: manager + " run build"}
			if got := nameWithoutValues(step); got != step.Name {
				t.Errorf("got %q, want %q", got, step.Name)
			}
		}
	})
	t.Run("An unknown executable stays private.", func(t *testing.T) {
		step := &progress.Step{Format: "%s run build", Name: "/private/path run build"}
		if got := nameWithoutValues(step); got != "" {
			t.Errorf("got %q, want an empty step name", got)
		}
	})
}
