package progress

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

func record(t *testing.T) (context.Context, *[]string) {
	var seen []string
	return WithObserver(t.Context(), func(e Event) {
		where := ""
		for step := e.Step; step != nil; step = step.Parent {
			where = "/" + step.Name + where
		}
		seen = append(seen, fmt.Sprintf("%d %s %q %v", e.Kind, where, e.Text, e.Err))
	}), &seen
}

func TestStart(t *testing.T) {
	t.Run("a step inside a step knows its parent and how it ended", func(t *testing.T) {
		ctx, seen := record(t)
		_ = func() (err error) {
			ctx, end := Start(ctx, "Releasing %s", "web")
			defer end(&err)
			return func() (err error) {
				ctx, end := Start(ctx, "uploading")
				defer end(&err)
				Update(ctx, "half")
				return errors.New("no network")
			}()
		}()
		want := []string{
			fmt.Sprintf(`%d /Releasing web "Releasing web" <nil>`, StepStarted),
			fmt.Sprintf(`%d /Releasing web/uploading "uploading" <nil>`, StepStarted),
			fmt.Sprintf(`%d /Releasing web/uploading "half" <nil>`, StepUpdated),
			fmt.Sprintf(`%d /Releasing web/uploading "uploading" no network`, StepEnded),
			fmt.Sprintf(`%d /Releasing web "Releasing web" no network`, StepEnded),
		}
		if !slices.Equal(*seen, want) {
			t.Errorf("got  %q\nwant %q", *seen, want)
		}
	})
	t.Run("a step that panics did not succeed", func(t *testing.T) {
		ctx, seen := record(t)
		func() {
			defer func() {
				if recover() == nil {
					t.Error("the panic was swallowed")
				}
			}()
			var err error
			_, end := Start(ctx, "Building")
			defer end(&err)
			panic("boom")
		}()
		if got, want := (*seen)[1], fmt.Sprintf(`%d /Building "Building" panic: boom`, StepEnded); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})
	t.Run("progress nobody observes is dropped", func(t *testing.T) {
		var err error
		ctx, end := Start(t.Context(), "Building")
		Warn(ctx, "careful")
		end(&err)
	})
}

func TestOutput(t *testing.T) {
	t.Run("is whole lines that cannot move the cursor", func(t *testing.T) {
		ctx, seen := record(t)
		output := NewOutput(ctx)
		for _, part := range []string{"one", " line\r\n\x1b[2K\x1b[31mred\x1b[0m\n10%\r99%", "\r\n\x1b]0;title\x07last\x08"} {
			fmt.Fprint(output, part)
		}
		if got, want := output.Finish(), "one line\nred\n99%\nlast\n"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if len(*seen) != 4 {
			t.Errorf("printed %q", *seen)
		}
	})
}
