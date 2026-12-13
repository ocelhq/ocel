package terminal

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/failure"
)

func TestOnlyTypingTheNameConfirms(t *testing.T) {
	someoneIsThere(t)
	for typed, want := range map[string]failure.Code{
		"web\n":   "",
		" web \n": "",
		"yes\n":   failure.NotConfirmed,
		"WEB\n":   failure.NotConfirmed,
		"\n":      failure.NotConfirmed,
		"":        failure.NotConfirmed,
	} {
		var out strings.Builder
		err := Open(&out).ConfirmDestroy(t.Context(), strings.NewReader(typed), "web", []string{"function ocel-web"})
		var known *failure.Error
		if errors.As(err, &known); (want == "") != (err == nil) || known != nil && known.Code != want {
			t.Errorf("typing %q gave %v, want code %q", typed, err, want)
		}
		if !strings.Contains(out.String(), "  function ocel-web\n\nType web to destroy it: ") {
			t.Errorf("asked\n%s", out.String())
		}
	}
}

func TestWithoutATerminalNothingIsConfirmedButItIsListed(t *testing.T) {
	var out strings.Builder
	err := Open(&out).ConfirmDestroy(t.Context(), strings.NewReader("web\n"), "web", []string{"function ocel-web"})
	var known *failure.Error
	if !errors.As(err, &known) || known.Code != failure.ConfirmationRequired || !strings.HasSuffix(out.String(), "  function ocel-web\n") {
		t.Errorf("got %v after\n%s", err, out.String())
	}
}

func TestAnInterruptEndsTheQuestion(t *testing.T) {
	someoneIsThere(t)
	silent, _ := io.Pipe()
	var out strings.Builder
	screen := Open(&out)
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(interrupt.Err)
	err := screen.ConfirmDestroy(ctx, silent, "web", nil)
	if !errors.Is(err, interrupt.Err) {
		t.Errorf("err = %v", err)
	}
	screen.Fail(err, "")
	if !strings.HasSuffix(out.String(), "Type web to destroy it: \n\nInterrupted.\n") {
		t.Errorf("got\n%s", out.String())
	}
}

func someoneIsThere(t *testing.T) {
	t.Helper()
	real := canAnswer
	canAnswer = func(io.Reader) bool { return true }
	t.Cleanup(func() { canAnswer = real })
}
