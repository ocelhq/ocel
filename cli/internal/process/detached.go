package process

import (
	"os"
	"os/exec"
)

func StartDetached(program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.Dir = os.TempDir()
	if err := startDetached(cmd); err != nil {
		return err
	}
	return cmd.Process.Release()
}
