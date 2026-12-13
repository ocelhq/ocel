package terminal

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/failure"
)

func TestFail(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		log  string
		want string
	}{
		"known, wrapped": {
			fmt.Errorf("build web: %w", failure.New(failure.BuildFailed, "npm run build failed").WithHint("fix it").WithCause(errors.New("exit status 1"))),
			"",
			"Error: build web: npm run build failed: exit status 1 (build_failed)\nHint: fix it\n",
		},
		"with what the failed program printed": {
			failure.New(failure.AppUnhealthy, "web doesn't start").WithHint("read it").WithOutput("Error: boom\n  at app.js\n"),
			".ocel/runs/1/ocel.log",
			"  Error: boom\n    at app.js\n\nError: web doesn't start (app_unhealthy)\nHint: read it\nLog:  .ocel/runs/1/ocel.log\n",
		},
		"nobody expected it": {
			errors.New("index out of range"),
			"",
			"Error: index out of range\nHint: this is a bug in ocel; please report it\n",
		},
		"files that can't be written": {
			&fs.PathError{Op: "open", Path: ".ocel", Err: fs.ErrPermission},
			"",
			"Error: open .ocel: permission denied (files_unavailable)\nHint: check that the disk has space and that you may read and write here\n",
		},
		"interrupted inside another failure": {
			failure.New(failure.BuildFailed, "npm run build failed").WithHint("fix it").WithCause(interrupt.Err),
			"",
			"Interrupted.\n",
		},
		"interrupted, saying what is live": {
			failure.New(failure.Interrupted, "interrupted").WithHint("The release that was live still is.").WithCause(interrupt.Err),
			"",
			"Interrupted. The release that was live still is.\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			Open(&out).Fail(tc.err, tc.log)
			if out.String() != tc.want {
				t.Errorf("got %q\nwant %q", out.String(), tc.want)
			}
		})
	}
}
