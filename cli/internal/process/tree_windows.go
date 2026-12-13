package process

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

func startInOwnTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

func askTreeToStop(cmd *exec.Cmd) { killTree(cmd) }

func killTree(cmd *exec.Cmd) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}

func waitForTree(*exec.Cmd, time.Duration) {}
