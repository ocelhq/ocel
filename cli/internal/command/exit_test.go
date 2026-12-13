package command

import (
	"errors"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/failure"
)

func TestExitCode(t *testing.T) {
	for want, err := range map[int]error{
		0:   nil,
		1:   errors.New("disk full"),
		2:   failure.New(failure.InvalidUsage, "unknown flag: --x").WithHint("run ocel --help"),
		130: failure.New(failure.BuildFailed, "npm run build failed").WithHint("fix it").WithCause(interrupt.Err),
	} {
		if got := ExitCode(err); got != want {
			t.Errorf("ExitCode(%v) = %d, want %d", err, got, want)
		}
	}
}
