package telemetry

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ocelhq/ocel/cli/internal/agentenv"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/userconfig"
	"github.com/ocelhq/ocel/pkg/progress"
)

type Usage struct {
	Project *project.Project

	started time.Time

	mu      sync.Mutex
	failed  *progress.Step
	phases  map[string]int64
	created map[string]int
	deleted map[string]int
}

type Command struct {
	Name          string
	Flags         []string
	IsTerminal    bool
	ExitCode      int
	ErrorCode     string
	PanicFunction string
}

func Start() *Usage {
	return &Usage{started: time.Now(), phases: map[string]int64{}, created: map[string]int{}, deleted: map[string]int{}}
}

func (u *Usage) Observe(e progress.Event) {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch e.Kind {
	case progress.Created:
		u.created[e.Resource.Type]++
	case progress.Deleted:
		u.deleted[e.Resource.Type]++
	case progress.StepEnded:
		if e.Step.Parent == nil {
			u.phases[nameWithoutValues(e.Step)] += e.At.Sub(e.Step.Started).Milliseconds()
		}
		if e.Err != nil && !u.failed.IsIn(e.Step) {
			u.failed = e.Step
		}
	}
}

func (u *Usage) Record(ctx context.Context, c Command, show func(text string)) {
	mode := currentMode()
	if mode == off || mode == on && !isNoticeShown() {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.record(mode, "command_completed", u.commandProperties(c), show)
	if c.Name == "deploy" && u.Project != nil {
		u.record(mode, "deploy_completed", u.deployProperties(c), show)
		if c.ExitCode == 0 && mode == on {
			_ = userconfig.MarkDeployed()
		}
	}
	if mode != on {
		return
	}
	if _, ci := agentenv.Detect(os.Getenv); ci != "" {
		Flush(ctx)
	} else {
		startFlush()
	}
}

func (u *Usage) record(mode mode, name string, properties map[string]any, show func(text string)) {
	event, err := newEvent(name, properties)
	if err != nil {
		return
	}
	if mode == debug {
		show("[telemetry] " + event.String())
		return
	}
	if spool, err := openSpool(); err == nil {
		_ = spool.append(event)
	}
}

func (u *Usage) commandProperties(c Command) map[string]any {
	provider := ""
	if u.Project != nil {
		provider = u.Project.Provider.ID
	}
	return map[string]any{
		"command":        c.Name,
		"flags":          append([]string{}, c.Flags...),
		"exit_code":      c.ExitCode,
		"error_code":     c.ErrorCode,
		"failed_step":    u.failedStep(c),
		"panic_function": c.PanicFunction,
		"duration_ms":    time.Since(u.started).Milliseconds(),
		"tty":            c.IsTerminal,
		"provider":       provider,
	}
}

func (u *Usage) deployProperties(c Command) map[string]any {
	properties := describeProject(*u.Project)
	properties["success"] = c.ExitCode == 0
	properties["error_code"] = c.ErrorCode
	properties["failed_step"] = u.failedStep(c)
	properties["phase_ms"] = u.phases
	properties["resources_created"] = u.created
	properties["resources_deleted"] = u.deleted
	properties["first_deploy"] = !userconfig.HasDeployed()
	return properties
}

func (u *Usage) failedStep(c Command) string {
	if c.ExitCode == 0 || u.failed == nil {
		return ""
	}
	return nameWithoutValues(u.failed)
}

func nameWithoutValues(step *progress.Step) string {
	switch step.Name {
	case "npm run build", "pnpm run build", "yarn run build", "bun run build":
		return step.Name
	}
	name, _, _ := strings.Cut(step.Format, "%")
	return strings.TrimSpace(name)
}
