package build

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
)

func runBuildScript(ctx context.Context, dir string, log io.Writer, env ...string) error {
	cmd := exec.CommandContext(ctx, "npm", "run", "build", "--if-present")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("npm run build: %w", err)
	}
	return nil
}
