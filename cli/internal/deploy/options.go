package deploy

import (
	"errors"
	"io"

	"github.com/ocelhq/ocel/cli/internal/project"
)

var ErrNoProvider = errors.New("no provider specified")

type Options struct {
	Project  project.Project
	Progress func(Event)
	BuildLog io.Writer
}

type Event struct {
	Message string
}

func (o Options) validate() error {
	if o.Project.Provider == nil {
		return ErrNoProvider
	}
	return nil
}

func (o Options) report(message string) {
	if o.Progress != nil {
		o.Progress(Event{Message: message})
	}
}
