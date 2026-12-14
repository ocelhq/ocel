package terminal

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"syscall"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/failure"
)

const bugHint = "this is a bug in ocel; please report it"

func (s *Screen) Fail(err error, logFile string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live.clear()
	code, hint, output := describe(err)
	if output == "" {
		s.printBlankLine()
	}
	if code == failure.Interrupted {
		s.print(strings.TrimSpace("Interrupted. " + hint))
		return
	}
	if output != "" {
		s.print(indent(output))
		s.print("")
	}

	suffix := ""
	if code != "" {
		suffix = " " + s.paint(grey, "("+string(code)+")")
	}
	s.print(s.paint(boldRed, "Error:") + " " + err.Error() + suffix)
	s.print(s.paint(bold, "Hint:") + " " + hint)
	if logFile != "" {
		s.print(s.paint(grey, "Log:  "+logFile))
	}
}

func wasInterrupted(err error) bool {
	return errors.Is(err, interrupt.Err) || errors.Is(err, context.Canceled)
}

func Code(err error) failure.Code {
	code, _, _ := describe(err)
	return code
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
