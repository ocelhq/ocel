package clierror

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/provider"
)

func TestExitCodeAndOutput(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		exit   int
		output string
	}{
		"uncoded": {
			errors.New("disk full"), 1, "Error: disk full\n",
		},
		"coded with a hint, wrapped": {
			fmt.Errorf("build web: %w", New(BuildFailed, "npm run build failed").WithCause(errors.New("exit status 1")).WithHint("read the log above")),
			1, "Error: build web: npm run build failed: exit status 1 (build_failed)\nHint: read the log above\n",
		},
		"from a provider, wrapped": {
			fmt.Errorf("release web: %w", &provider.Error{Kind: provider.Denied, Message: "can't create the role", Hint: "ask for iam:CreateRole"}),
			1, "Error: release web: can't create the role (provider_denied)\nHint: ask for iam:CreateRole\n",
		},
		"usage": {
			New(InvalidUsage, "unknown flag: --x"), 2, "Error: unknown flag: --x (invalid_usage)\n",
		},
		"interrupted inside a coded error": {
			New(BuildFailed, "npm run build failed").WithCause(interrupt.Err), 130, "Interrupted\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			Print(&out, tc.err)
			if got := ExitCode(tc.err); got != tc.exit || out.String() != tc.output {
				t.Errorf("exit %d and output %q, want %d and %q", got, out.String(), tc.exit, tc.output)
			}
		})
	}
}

func TestExitCodeOfSuccessIsZero(t *testing.T) {
	if got := ExitCode(nil); got != 0 {
		t.Errorf("got %d, want 0", got)
	}
}
