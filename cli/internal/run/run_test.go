package run

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ocelhq/ocel/cli/internal/dotocel"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/tracing"
)

func start(t *testing.T, dir string) (context.Context, *Run) {
	t.Helper()
	ctx, r, err := Start(t.Context(), dir, "deploy")
	if err != nil {
		t.Fatal(err)
	}
	return progress.WithObserver(ctx, r.Observe), r
}

func TestStart(t *testing.T) {
	t.Run("the directory of a run says which command ran", func(t *testing.T) {
		dir := t.TempDir()
		_, first := start(t, dir)
		_, second := start(t, dir)
		for _, r := range []*Run{first, second} {
			r.End(nil)
			if name := filepath.Base(filepath.Dir(r.LogFile)); !regexp.MustCompile(`^\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d_deploy(-02)?$`).MatchString(name) {
				t.Errorf("the directory is called %s", name)
			}
		}
	})
	t.Run("the log holds everything in local time", func(t *testing.T) {
		useFixedTimeZone(t)
		ctx, r := start(t, t.TempDir())
		err := func(ctx context.Context) (err error) {
			ctx, end := progress.Start(ctx, "Building web")
			defer end(&err)
			progress.Warn(ctx, "public/ left out")
			progress.ReportCreated(ctx, "aws:iam:Role", "ocel-web")
			progress.ReportDeleted(ctx, "aws:iam:Role", "ocel-web")
			output := progress.NewOutput(ctx)
			_, _ = output.Write([]byte("compiling\n"))
			return failure.New(failure.BuildFailed, "npm run build failed").WithHint("fix it").WithOutput("no such file\nat a.ts\n")
		}(ctx)
		r.End(err)

		raw, readErr := os.ReadFile(r.LogFile)
		if readErr != nil {
			t.Fatal(readErr)
		}
		want := regexp.MustCompile(`^ocel deploy, \d{4}-\d\d-\d\d \d\d:\d\d:\d\d \(times are local, UTC\+03:00\), version \S+
\S+ INFO  Building web
\S+ WARN  public/ left out
\S+ INFO  \+ aws:iam:Role ocel-web
\S+ INFO  - aws:iam:Role ocel-web
\S+ DEBUG compiling
\S+ ERROR Building web failed after 0.0s: npm run build failed
\S+ ERROR no such file
                   at a.ts
\S+ ERROR failed after \d+\.\ds: npm run build failed \(build_failed\)
$`)
		if !want.Match(raw) {
			t.Errorf("got\n%s", raw)
		}
		if hour := time.Now().UTC().Add(3 * time.Hour).Format("2006-01-02_15"); filepath.Base(filepath.Dir(r.LogFile))[:13] != hour {
			t.Errorf("the run is in %s, want it named after %s", r.LogFile, hour)
		}
	})
	t.Run("only the last runs are kept", func(t *testing.T) {
		dir := t.TempDir()
		var last *Run
		for range runsToKeep + 3 {
			_, last = start(t, dir)
			last.End(errors.New("boom"))
		}
		kept, err := os.ReadDir(dotocel.Runs(dir))
		if err != nil || len(kept) != runsToKeep {
			t.Fatalf("kept %d runs, %v", len(kept), err)
		}
		if _, err := os.Stat(last.LogFile); err != nil {
			t.Error(err)
		}
	})
	t.Run("the trace nests calls under their step without what they carried", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		defer server.Close()
		ctx, r := start(t, t.TempDir())
		func() {
			var err error
			ctx, end := progress.Start(ctx, "Releasing web")
			defer end(&err)
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/path?token=in-the-query", strings.NewReader("in-the-body"))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Authorization", "in-a-header")
			response, err := tracing.RoundTrip(request)
			if err != nil {
				t.Fatal(err)
			}
			_ = response.Body.Close()
		}()
		r.End(nil)

		raw, err := os.ReadFile(filepath.Join(filepath.Dir(r.LogFile), "trace.json"))
		if err != nil {
			t.Fatal(err)
		}
		log, err := os.ReadFile(r.LogFile)
		if err != nil {
			t.Fatal(err)
		}
		if want := regexp.MustCompile(`DEBUG GET http://\S+/path \d+ms 404\n`); !want.Match(log) {
			t.Errorf("the log has no line for the request:\n%s", log)
		}
		if strings.Contains(string(raw)+string(log), "in-") {
			t.Errorf("the request's contents were kept:\n%s\n%s", raw, log)
		}

		var trace otlpTrace
		if err := json.Unmarshal(raw, &trace); err != nil {
			t.Fatal(err)
		}
		parents, names := map[string]string{}, map[string]string{}
		for _, scope := range trace.ResourceSpans[0].ScopeSpans {
			for _, span := range scope.Spans {
				parents[span.Name], names[span.SpanID] = span.ParentSpanID, span.Name
			}
		}
		call := "GET " + server.Listener.Addr().String()
		if names[parents[call]] != "Releasing web" || names[parents["Releasing web"]] != "ocel deploy" || parents["ocel deploy"] != "" {
			t.Errorf("the spans don't nest:\n%s", raw)
		}
	})
}

func useFixedTimeZone(t *testing.T) {
	t.Helper()
	before := time.Local
	time.Local = time.FixedZone("EAT", 3*60*60)
	t.Cleanup(func() { time.Local = before })
}
