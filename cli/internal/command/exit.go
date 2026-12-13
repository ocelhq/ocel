package command

import (
	"errors"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/failure"
)

const (
	exitFailure = 1
	exitUsage   = 2
)

func isInterruption(err error) bool { return errors.Is(err, interrupt.Err) }

func ExitCode(err error) int {
	var known *failure.Error
	switch {
	case err == nil:
		return 0
	case isInterruption(err):
		return interrupt.ExitCode
	case errors.As(err, &known) && known.Code == failure.InvalidUsage:
		return exitUsage
	default:
		return exitFailure
	}
}
