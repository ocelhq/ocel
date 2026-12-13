package build

import (
	"context"
	"io"
	"os"
	"os/exec"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/process"
)

func runBuildScript(ctx context.Context, dir string, log io.Writer, env ...string) error {
	cmd := exec.Command("npm", "run", "build", "--if-present")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = log, log
	if err := process.Run(ctx, cmd); err != nil {
		return clierror.New(clierror.BuildFailed, "npm run build failed").WithCause(err)
	}
	return nil
}
