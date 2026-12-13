package process

import (
	"context"
	"os/exec"
	"sync"
	"time"
)

const stopGracePeriod = 5 * time.Second

var (
	runningMu sync.Mutex
	running   = map[*exec.Cmd]struct{}{}
)

func Run(ctx context.Context, cmd *exec.Cmd) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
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
	err := cmd.Wait()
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
