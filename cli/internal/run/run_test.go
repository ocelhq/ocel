package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

func start(t *testing.T, dir string) *Run {
	t.Helper()
	r, err := Start(dir, "deploy")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTheLogHoldsEverythingInLocalTime(t *testing.T) {
	inNairobi(t)
	r := start(t, t.TempDir())
	ctx := progress.WithObserver(t.Context(), r.Observe)
	err := func(ctx context.Context) (err error) {
		ctx, end := progress.Start(ctx, "Building web")
		defer end(&err)
		progress.Warn(ctx, "public/ was left out")
		output := progress.NewOutput(ctx)
		_, _ = output.Write([]byte("compiling\n"))
		return failure.New(failure.BuildFailed, "npm run build failed").WithHint("fix it").WithOutput("no such file\nat a.ts\n")
	}(ctx)
	r.End(err)

	raw, readErr := os.ReadFile(r.LogFile)
	if readErr != nil {
		t.Fatal(readErr)
	}
	want := regexp.MustCompile(`^ocel deploy, \d{4}-\d\d-\d\d \d\d:\d\d:\d\d \(times are local, UTC\+03:00\)
\S+ INFO  Building web
\S+ WARN  public/ was left out
\S+ DEBUG compiling
\S+ ERROR Building web failed after 0.0s: npm run build failed
\S+ ERROR no such file
                   at a.ts
\S+ ERROR failed after 0.0s: npm run build failed \(build_failed\)
$`)
	if !want.Match(raw) {
		t.Errorf("got\n%s", raw)
	}
	if hour := time.Now().UTC().Add(3 * time.Hour).Format("2006-01-02_15"); filepath.Base(filepath.Dir(r.LogFile))[:13] != hour {
		t.Errorf("the run is in %s, want it named after %s", r.LogFile, hour)
	}
}

func inNairobi(t *testing.T) {
	t.Helper()
	before := time.Local
	time.Local = time.FixedZone("EAT", 3*60*60)
	t.Cleanup(func() { time.Local = before })
}

func TestOnlyTheLastRunsAreKept(t *testing.T) {
	dir := t.TempDir()
	var last *Run
	for range runsToKeep + 3 {
		last = start(t, dir)
		last.End(errors.New("boom"))
	}
	kept, err := os.ReadDir(filepath.Join(dir, ".ocel", "runs"))
	if err != nil || len(kept) != runsToKeep {
		t.Fatalf("kept %d runs, %v", len(kept), err)
	}
	if _, err := os.Stat(last.LogFile); err != nil {
		t.Error(err)
	}
}
