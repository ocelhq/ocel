//go:build unix

package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var errStopped = errors.New("stopped")

func runTree(t *testing.T, script string) (grandchild int, cancel context.CancelCauseFunc, result <-chan error) {
	t.Helper()
	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancelCause(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Command{Args: []string{"sh", "-c", script}, Env: append(os.Environ(), "PID_FILE="+pidFile)})
	}()
	for range 200 {
		raw, _ := os.ReadFile(pidFile)
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
			return pid, cancel, done
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the grandchild never started")
	return 0, nil, nil
}

func isRunning(pid int) bool {
	for range 100 {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

const grandchildScript = `sh -c 'echo $$ > "$PID_FILE"; while :; do sleep 0.1; done' & wait`

func TestRun(t *testing.T) {
	t.Run("cancelling stops the whole tree", func(t *testing.T) {
		pid, cancel, result := runTree(t, grandchildScript)
		cancel(errStopped)
		if err := <-result; !errors.Is(err, errStopped) {
			t.Errorf("err = %v, want the reason for cancelling", err)
		}
		if isRunning(pid) {
			t.Error("the grandchild is still running")
		}
	})
	t.Run("returns the exit error", func(t *testing.T) {
		var exit *exec.ExitError
		if err := Run(t.Context(), Command{Args: []string{"sh", "-c", "exit 3"}}); !errors.As(err, &exit) || exit.ExitCode() != 3 {
			t.Errorf("err = %v, want exit status 3", err)
		}
	})
}

func TestKillAll(t *testing.T) {
	t.Run("stops a tree that ignores signals", func(t *testing.T) {
		pid, _, result := runTree(t, `trap "" TERM INT; `+grandchildScript)
		KillAll()
		if err := <-result; err == nil {
			t.Error("got nil, want an error")
		}
		if isRunning(pid) {
			t.Error("the grandchild is still running")
		}
	})
}
