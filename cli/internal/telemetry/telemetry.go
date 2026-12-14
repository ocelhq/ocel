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

type Command struct {
	Name      string
	Provider  string
	Framework string

	tell      func(text string)
	mode      mode
	installID string
	started   time.Time

	mu     sync.Mutex
	failed *progress.Step
}

func Begin(name string, tell func(text string)) *Command {
	c := &Command{Name: name, tell: tell, mode: currentMode(), started: time.Now()}
	if c.mode != on {
		return c
	}
	id, isNew, err := installID()
	if err != nil {
		c.mode = off
		return c
	}
	c.installID = id
	if isNew {
		tell(notice)
	}
	return c
}

func (c *Command) Observe(e progress.Event) {
	if e.Kind != progress.StepEnded || e.Err == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.failed.IsIn(e.Step) {
		c.failed = e.Step
	}
}

func (c *Command) End(ctx context.Context, err error, code failure.Code) {
	if c.mode == off {
		return
	}
	event := newEvent(c.installID, c.properties(err, code))
	if c.mode == debug {
		c.tell(event.String())
		return
	}
	_ = event.send(ctx)
}

func (c *Command) properties(err error, code failure.Code) map[string]any {
	if err != nil && code == "" {
		code = "unexpected"
	}
	return map[string]any{
		"command":        c.Name,
		"succeeded":      err == nil,
		"error_code":     code,
		"failed_step":    c.failedStep(err),
		"duration_ms":    time.Since(c.started).Milliseconds(),
		"provider":       c.Provider,
		"framework":      c.Framework,
		"version":        version.String(),
		"os":             runtime.GOOS,
		"arch":           runtime.GOARCH,
		"ci":             isSet("CI"),
		"$geoip_disable": true,
	}
}

func (c *Command) failedStep(err error) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil || c.failed == nil {
		return ""
	}
	withoutNames, _, _ := strings.Cut(c.failed.Format, "%")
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
