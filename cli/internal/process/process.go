package process

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/ocelhq/ocel/pkg/tracing"
)

const stopGracePeriod = 5 * time.Second

var (
	runningMu sync.Mutex
	running   = map[*exec.Cmd]struct{}{}
)

type Command struct {
	Args   []string
	Dir    string
	Env    []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

func Run(ctx context.Context, command Command) (err error) {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	cmd := exec.Command(command.Args[0], command.Args[1:]...)
	cmd.Dir, cmd.Env = command.Dir, command.Env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = command.Stdin, command.Stdout, command.Stderr

	line := strings.Join(command.Args, " ")
	_, span := tracing.Start(ctx, line, tracing.ProcessCommand.String(line))
	defer func() {
		if cmd.ProcessState != nil {
			span.SetAttributes(tracing.ProcessExit.Int(cmd.ProcessState.ExitCode()))
		}
		tracing.End(span, err)
	}()

	startInOwnTree(cmd)
	if err := start(cmd); err != nil {
		return err
	}

	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		askTreeToStop(cmd)
		waitForTree(cmd, stopGracePeriod)
		killTree(cmd)
	})
	err = cmd.Wait()
	if !stop() {
		<-stopped
	}
	forget(cmd)

	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func KillAll() {
	runningMu.Lock()
	defer runningMu.Unlock()
	for cmd := range running {
		killTree(cmd)
	}
}

func start(cmd *exec.Cmd) error {
	runningMu.Lock()
	defer runningMu.Unlock()
	if err := cmd.Start(); err != nil {
		return err
	}
	running[cmd] = struct{}{}
	return nil
}

func forget(cmd *exec.Cmd) {
	runningMu.Lock()
	defer runningMu.Unlock()
	delete(running, cmd)
}
