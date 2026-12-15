package terminal

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

var shop = provider.ProjectID{Name: "shop", Environment: "production"}

var web = []resource.Resource{resource.New("aws:lambda:Function", "ocel-web")}

func TestScreen_ConfirmDestroy(t *testing.T) {
	t.Run("only typing the name confirms", func(t *testing.T) {
		fakeTerminal(t)
		for typed, want := range map[string]failure.Code{
			"shop\n":   "",
			" shop \n": "",
			"yes\n":    failure.NotConfirmed,
			"SHOP\n":   failure.NotConfirmed,
			"\n":       failure.NotConfirmed,
			"":         failure.NotConfirmed,
		} {
			var out strings.Builder
			err := Open(&out).ConfirmDestroy(t.Context(), strings.NewReader(typed), shop, web)
			var known *failure.Error
			if errors.As(err, &known); (want == "") != (err == nil) || known != nil && known.Code != want {
				t.Errorf("typing %q gave %v, want code %q", typed, err, want)
			}
			if !strings.Contains(out.String(), "  - aws:lambda:Function  ocel-web\n\nType shop to destroy project \"shop\": ") {
				t.Errorf("asked\n%s", out.String())
			}
		}
	})
	t.Run("without a terminal nothing is confirmed but it is listed", func(t *testing.T) {
		var out strings.Builder
		err := Open(&out).ConfirmDestroy(t.Context(), strings.NewReader("shop\n"), shop, web)
		var known *failure.Error
		if !errors.As(err, &known) || known.Code != failure.ConfirmationRequired || !strings.HasSuffix(out.String(), "  - aws:lambda:Function  ocel-web\n") {
			t.Errorf("got %v after\n%s", err, out.String())
		}
	})
	t.Run("an interrupt ends the question", func(t *testing.T) {
		fakeTerminal(t)
		silent, _ := io.Pipe()
		var out strings.Builder
		screen := Open(&out)
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(interrupt.Err)
		err := screen.ConfirmDestroy(ctx, silent, shop, nil)
		if !errors.Is(err, interrupt.Err) {
			t.Errorf("err = %v", err)
		}
		screen.Fail(err, "")
		if !strings.HasSuffix(out.String(), "Type shop to destroy project \"shop\": \n\nInterrupted.\n") {
			t.Errorf("got\n%s", out.String())
		}
	})
	t.Run("what was listed is not repeated unless the destroy stopped", func(t *testing.T) {
		fakeTerminal(t)
		for _, tc := range []struct {
			fail   error
			repeat bool
		}{{nil, false}, {errors.New("boom"), true}} {
			var out strings.Builder
			screen := Open(&out)
			if err := screen.ConfirmDestroy(t.Context(), strings.NewReader("shop\n"), shop, web); err != nil {
				t.Fatal(err)
			}
			func() {
				err := tc.fail
				ctx, end := progress.Start(progress.WithObserver(t.Context(), screen.Observe), "Destroying web")
				defer end(&err)
				progress.ReportDeleted(ctx, "aws:lambda:Function", "ocel-web")
			}()
			_, after, _ := strings.Cut(out.String(), "Destroying web")
			if strings.Contains(after, "ocel-web") != tc.repeat {
				t.Errorf("after %v, got\n%s", tc.fail, out.String())
			}
		}
	})
	t.Run("resources are muted under a step but not when asked about", func(t *testing.T) {
		fakeTerminal(t)
		var out strings.Builder
		screen := Open(&out)
		screen.colour = true
		if err := screen.ConfirmDestroy(t.Context(), strings.NewReader("shop\n"), shop, web); err != nil {
			t.Fatal(err)
		}
		progress.ReportCreated(progress.WithObserver(t.Context(), screen.Observe), "aws:iam:Role", "ocel-web")
		for _, want := range []string{
			"  \x1b[31m-\x1b[0m aws:lambda:Function  ocel-web\n",
			"  \x1b[32m+\x1b[0m \x1b[2maws:iam:Role  ocel-web\x1b[0m\n",
		} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("got %q, want it to hold %q", out.String(), want)
			}
		}
	})
}

func fakeTerminal(t *testing.T) {
	t.Helper()
	real := canAnswer
	canAnswer = func(io.Reader) bool { return true }
	t.Cleanup(func() { canAnswer = real })
}
