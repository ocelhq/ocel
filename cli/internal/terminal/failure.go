package terminal

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"syscall"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/failure"
)

const bugHint = "this is a bug in ocel; please report it"

func PrintFailure(w io.Writer, err error) {
	code, hint, output := describe(err)
	if code == failure.Interrupted {
		fmt.Fprintln(w, strings.TrimSpace("Interrupted. "+hint))
		return
	}
	if output != "" {
		fmt.Fprintf(w, "%s\n\n", indent(output))
	}
	if code == "" {
		fmt.Fprintf(w, "Error: %v\n", err)
	} else {
		fmt.Fprintf(w, "Error: %v (%s)\n", err, code)
	}
	fmt.Fprintf(w, "Hint: %s\n", hint)
}

func describe(err error) (code failure.Code, hint, output string) {
	var known *failure.Error
	isKnown := errors.As(err, &known)
	switch {
	case errors.Is(err, interrupt.Err):
		if isKnown && known.Code == failure.Interrupted {
			hint = known.Hint
		}
		return failure.Interrupted, hint, ""
	case isKnown:
		return known.Code, known.Hint, known.Output
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.ENOSPC):
		return failure.FilesUnavailable, "check that the disk has space and that you may read and write here", ""
	default:
		return "", bugHint, ""
	}
}

func indent(text string) string {
	return "  " + strings.ReplaceAll(strings.Trim(text, "\n"), "\n", "\n  ")
}
