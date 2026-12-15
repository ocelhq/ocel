package terminal

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ocelhq/ocel/pkg/progress"
)

func deployWeb(ctx context.Context, fail error) (err error) {
	progress.Announce(ctx, "web → aws")
	ctx, end := progress.Start(ctx, "Releasing web")
	defer end(&err)
	progress.ReportCreated(ctx, "aws:s3:Bucket", "ocel-1")
	progress.ReportCreated(ctx, "aws:lambda:Function", "ocel-web")
	progress.ReportDeleted(ctx, "aws:iam:Role", "ocel-web")
	progress.Warn(ctx, "public/ was left out")
	progress.Note(ctx, "web is Express")
	func() {
		var err error
		ctx, end := progress.Start(ctx, "uploading")
		defer end(&err)
		progress.Update(ctx, "uploading 1.0 of 2.0 MB")
	}()
	return fail
}

func TestScreen(t *testing.T) {
	t.Run("without a terminal each step has a line at its start and end", func(t *testing.T) {
		for name, tc := range map[string]struct {
			verbose bool
			fail    error
			want    string
		}{
			"success": {
				want: "web → aws\n\nReleasing web\n✓ Releasing web  0.0s\n  + aws:s3:Bucket        ocel-1\n  + aws:lambda:Function  ocel-web\n  - aws:iam:Role         ocel-web\n! public/ was left out\n",
			},
			"failure": {
				fail: errors.New("boom"),
				want: "web → aws\n\nReleasing web\n✗ Releasing web  0.0s\n  + aws:s3:Bucket        ocel-1\n  + aws:lambda:Function  ocel-web\n  - aws:iam:Role         ocel-web\n! public/ was left out\n",
			},
			"interrupted": {
				fail: context.Canceled,
				want: "web → aws\n\nReleasing web\n! Releasing web  stopped after 0.0s\n  + aws:s3:Bucket        ocel-1\n  + aws:lambda:Function  ocel-web\n  - aws:iam:Role         ocel-web\n! public/ was left out\n",
			},
			"verbose": {
				verbose: true,
				want:    "web → aws\n\nReleasing web\n  web is Express\n  uploading\n✓ Releasing web  0.0s\n  + aws:s3:Bucket        ocel-1\n  + aws:lambda:Function  ocel-web\n  - aws:iam:Role         ocel-web\n! public/ was left out\n",
			},
		} {
			t.Run(name, func(t *testing.T) {
				var out strings.Builder
				screen := Open(&out)
				screen.Verbose = tc.verbose
				_ = deployWeb(progress.WithObserver(t.Context(), screen.Observe), tc.fail)
				screen.Close()
				if out.String() != tc.want {
					t.Errorf("got\n%s\nwant\n%s", out.String(), tc.want)
				}
			})
		}
	})
	t.Run("what the user must do shows at once", func(t *testing.T) {
		var out strings.Builder
		screen := Open(&out)
		ctx := progress.WithObserver(t.Context(), screen.Observe)
		func() {
			var err error
			ctx, end := progress.Start(ctx, "Promoting web")
			defer end(&err)
			progress.Warn(ctx, "later")
			progress.Ask(ctx, "Add these records:\nCNAME  www.example.com  d1.cloudfront.net")
			if got, want := out.String(), "Promoting web\n! Add these records:\n  CNAME  www.example.com  d1.cloudfront.net\n"; got != want {
				t.Errorf("before the step ends: got\n%s\nwant\n%s", got, want)
			}
		}()
		screen.Close()
	})
}

func TestLiveLine(t *testing.T) {
	t.Run("follows the work and fits the terminal", func(t *testing.T) {
		start := time.Now()
		live := &liveLine{}
		outer := &progress.Step{Name: "Releasing web", Started: start}
		inner := &progress.Step{Name: "uploading", Parent: outer}
		for _, at := range []struct {
			event func()
			width int
			want  string
		}{
			{func() { live.update(progress.Event{Kind: progress.StepUpdated, Text: "Connecting to aws", At: start}) }, 80, "Connecting to aws"},
			{func() {
				live.update(progress.Event{Kind: progress.StepStarted, Step: outer, Text: outer.Name, At: start})
			}, 80, "Releasing web"},
			{func() { live.update(progress.Event{Kind: progress.StepStarted, Step: inner, Text: inner.Name}) }, 80, "Releasing web › uploading"},
			{func() { live.update(progress.Event{Kind: progress.StepUpdated, Step: inner, Text: "1 of 2 MB"}) }, 80, "Releasing web › 1 of 2 MB"},
			{func() {}, 30, "Releasing web › 1 …"},
			{func() { live.end(progress.Event{Step: inner}) }, 80, "Releasing web"},
			{func() { live.end(progress.Event{Step: outer}) }, 80, ""},
		} {
			at.event()
			text, took := live.text(at.width, start.Add(65*time.Second))
			if text != at.want || took != "1m05s" {
				t.Errorf("got %q after %s, want %q", text, took, at.want)
			}
		}
	})
}

func TestScreen_Close(t *testing.T) {
	t.Run("gives a live terminal its cursor back", func(t *testing.T) {
		var out strings.Builder
		screen := &Screen{out: &out, live: &liveLine{}, width: func() int { return 80 }, quit: make(chan struct{}), stopped: make(chan struct{})}
		go screen.animate()
		progress.Update(progress.WithObserver(t.Context(), screen.Observe), "Connecting to aws")
		screen.Close()
		screen.Close()
		if got := out.String(); !strings.Contains(got, hideCursor) || !strings.HasSuffix(got, clearLine+showCursor) {
			t.Errorf("got %q", got)
		}
	})
}
