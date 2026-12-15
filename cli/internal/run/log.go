package run

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdk "go.opentelemetry.io/otel/sdk/trace"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/tracing"
	"github.com/ocelhq/ocel/pkg/version"
)

type level string

const (
	debug   level = "DEBUG"
	info    level = "INFO"
	warning level = "WARN"
	failed  level = "ERROR"
)

type log struct {
	mu      sync.Mutex
	file    *os.File
	started time.Time
}

func openLog(path, command string, now time.Time) (*log, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = fmt.Fprintf(file, "ocel %s, %s (times are local, UTC%s), version %s\n", command, now.Format("2006-01-02 15:04:05"), now.Format("-07:00"), version.String())
	return &log{file: file, started: now}, err
}

func (l *log) observe(e progress.Event) {
	switch e.Kind {
	case progress.StepStarted:
		l.write(e.At, info, e.Text)
	case progress.StepEnded:
		took := e.At.Sub(e.Step.Started)
		if e.Err != nil {
			l.write(e.At, failed, fmt.Sprintf("%s failed after %s: %v", e.Text, seconds(took), e.Err))
			return
		}
		l.write(e.At, info, fmt.Sprintf("%s took %s", e.Text, seconds(took)))
	case progress.Announced:
		l.write(e.At, info, e.Text)
	case progress.Created:
		l.write(e.At, info, "+ "+e.Resource.String())
	case progress.Deleted:
		l.write(e.At, info, "- "+e.Resource.String())
	case progress.Warned, progress.Asked:
		l.write(e.At, warning, e.Text)
	case progress.Noted, progress.Printed:
		l.write(e.At, debug, e.Text)
	}
}

func (l *log) call(span sdk.ReadOnlySpan) {
	given := map[attribute.Key]string{}
	for _, found := range span.Attributes() {
		given[found.Key] = found.Value.String()
	}
	var call, answer string
	switch {
	case given[tracing.RPCService] != "":
		call, answer = given[tracing.RPCService]+"."+given[tracing.RPCMethod], given["exception.message"]
	case given[tracing.HTTPMethod] != "":
		call, answer = given[tracing.HTTPMethod]+" "+given[tracing.URL], given[tracing.HTTPStatus]
	case given[tracing.ProcessCommand] != "":
		call, answer = given[tracing.ProcessCommand], "exit "+given[tracing.ProcessExit]
	default:
		return
	}
	if span.Status().Description != "" {
		answer = span.Status().Description
	}
	took := span.EndTime().Sub(span.StartTime()).Milliseconds()
	l.write(span.EndTime(), debug, strings.TrimSpace(fmt.Sprintf("%s %dms %s", call, took, answer)))
}

func (l *log) end(err error) {
	now := time.Now()
	took := seconds(now.Sub(l.started))
	if err == nil {
		l.write(now, info, "finished in "+took)
	} else {
		var known *failure.Error
		code := failure.Code("unexpected")
		if errors.As(err, &known) {
			code = known.Code
			if known.Output != "" {
				l.write(now, failed, known.Output)
			}
		}
		l.write(now, failed, fmt.Sprintf("failed after %s: %v (%s)", took, err, code))
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.file.Close()
}

func (l *log) write(at time.Time, level level, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	const indent = "\n                   "
	fmt.Fprintf(l.file, "%s %-5s %s\n", at.Format("15:04:05.000"), level, strings.ReplaceAll(strings.Trim(text, "\n"), "\n", indent))
}

func seconds(d time.Duration) string { return fmt.Sprintf("%.1fs", d.Seconds()) }
