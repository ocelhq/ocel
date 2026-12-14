package process

import (
	"errors"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func startInOwnTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

func terminateTree(cmd *exec.Cmd) { killTree(cmd) }

func killTree(cmd *exec.Cmd) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}

func waitForTree(*exec.Cmd, time.Duration) {}

func startDetached(cmd *exec.Cmd) error {
	const detached = windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS
	outsideJob := exec.Command(cmd.Path, cmd.Args[1:]...)
	outsideJob.Dir = cmd.Dir
	outsideJob.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detached | windows.CREATE_BREAKAWAY_FROM_JOB}
	if err := outsideJob.Start(); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		cmd.Process = outsideJob.Process
		return err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detached}
	return cmd.Start()
}
