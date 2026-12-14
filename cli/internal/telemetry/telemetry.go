package telemetry

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/version"
)

var (
	Key  string
	Host string
)

const notice = `ocel sends anonymous usage data: which command ran, and whether it worked.
What it sends: https://ocel.dev/docs/telemetry
To turn it off: OCEL_TELEMETRY=0`

type Usage struct {
	Command   string
	Provider  string
	Framework string

	announce  func(text string)
	mode      mode
	installID string
	started   time.Time

	mu     sync.Mutex
	failed *progress.Step
}

func Start(command string, announce func(text string)) *Usage {
	u := &Usage{Command: command, announce: announce, mode: currentMode(), started: time.Now()}
	if u.mode != on {
		return u
	}
	id, isNew, err := installID()
	if err != nil {
		u.mode = off
		return u
	}
	u.installID = id
	if isNew {
		announce(notice)
	}
	return u
}

func (u *Usage) Observe(e progress.Event) {
	if e.Kind != progress.StepEnded || e.Err == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.failed.IsIn(e.Step) {
		u.failed = e.Step
	}
}

func (u *Usage) Send(ctx context.Context, err error, code failure.Code) {
	if u.mode == off {
		return
	}
	event := newEvent(u.installID, u.properties(err, code))
	if u.mode == debug {
		u.announce(event.String())
		return
	}
	_ = event.send(ctx)
}

func (u *Usage) properties(err error, code failure.Code) map[string]any {
	if err != nil && code == "" {
		code = "unexpected"
	}
	return map[string]any{
		"command":        u.Command,
		"succeeded":      err == nil,
		"error_code":     code,
		"failed_step":    u.failedStep(err),
		"duration_ms":    time.Since(u.started).Milliseconds(),
		"provider":       u.Provider,
		"framework":      u.Framework,
		"version":        version.String(),
		"os":             runtime.GOOS,
		"arch":           runtime.GOARCH,
		"ci":             isSet("CI"),
		"$geoip_disable": true,
	}
}

func (u *Usage) failedStep(err error) string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if err == nil || u.failed == nil {
		return ""
	}
	withoutNames, _, _ := strings.Cut(u.failed.Format, "%")
	return strings.TrimSpace(withoutNames)
}

type mode int

const (
	off mode = iota
	on
	debug
)

func currentMode() mode {
	switch setting := strings.ToLower(os.Getenv("OCEL_TELEMETRY")); {
	case setting == "debug":
		return debug
	case Key == "" || Host == "", setting == "0", setting == "false", setting == "off", isSet("DO_NOT_TRACK"):
		return off
	default:
		return on
	}
}

func isSet(variable string) bool {
	value := strings.ToLower(os.Getenv(variable))
	return value != "" && value != "0" && value != "false"
}
