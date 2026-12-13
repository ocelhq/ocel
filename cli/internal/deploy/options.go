package deploy

import (
	"io"

	"github.com/ocelhq/ocel/cli/internal/project"
)

type Options struct {
	Project  project.Project
	Progress func(Event)
	BuildLog io.Writer
}

type Event struct {
	Message string
}

func (o Options) report(message string) {
	if o.Progress != nil {
		o.Progress(Event{Message: message})
	}
}
