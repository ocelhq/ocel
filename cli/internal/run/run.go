package run

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/tracing"
)

const (
	stateDir   = ".ocel"
	runsToKeep = 10
)

type Run struct {
	LogFile string

	log   *log
	spans *recorder
	span  trace.Span
}

func Start(ctx context.Context, projectDir, command string) (context.Context, *Run, error) {
	state := filepath.Join(projectDir, stateDir)
	runs := filepath.Join(state, "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		return ctx, nil, err
	}
	if err := os.WriteFile(filepath.Join(state, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		return ctx, nil, err
	}
	keepNewest(runs, runsToKeep-1)
	now := time.Now()
	dir, err := makeRunDir(runs, now)
	if err != nil {
		return ctx, nil, err
	}

	path := filepath.Join(dir, "ocel.log")
	log, err := openLog(path, command, now)
	if err != nil {
		return ctx, nil, err
	}
	spans := &recorder{log: log}
	ctx, span := newTracerProvider(spans).Tracer("ocel").Start(ctx, "ocel "+command)
	return ctx, &Run{LogFile: path, log: log, spans: spans, span: span}, nil
}

func (r *Run) Observe(e progress.Event) { r.log.observe(e) }

func (r *Run) End(err error) {
	tracing.End(r.span, err)
	if err := r.spans.write(filepath.Join(filepath.Dir(r.LogFile), "trace.json")); err != nil {
		r.log.write(time.Now(), warning, "can't save the trace: "+err.Error())
	}
	r.log.end(err)
}

func makeRunDir(runs string, now time.Time) (string, error) {
	name := now.Format("2006-01-02_15-04-05")
	for attempt := 1; ; attempt++ {
		dir := filepath.Join(runs, name)
		if attempt > 1 {
			dir = fmt.Sprintf("%s-%02d", dir, attempt)
		}
		if err := os.Mkdir(dir, 0o755); !errors.Is(err, fs.ErrExist) {
			return dir, err
		}
	}
}

func keepNewest(runs string, count int) {
	entries, err := os.ReadDir(runs)
	if err != nil {
		return
	}
	for _, entry := range entries[:max(0, len(entries)-count)] {
		_ = os.RemoveAll(filepath.Join(runs, entry.Name()))
	}
}
