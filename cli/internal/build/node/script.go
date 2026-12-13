package node

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/process"
)

func runBuildScript(ctx context.Context, dir string, log io.Writer) error {
	cmd := exec.Command("npm", "run", "build")
	cmd.Dir = dir
	cmd.Env = os.Environ()
	cmd.Stdout, cmd.Stderr = log, log
	if err := process.Run(ctx, cmd); err != nil {
		return clierror.New(clierror.BuildFailed, "npm run build failed").WithCause(err)
	}
	return nil
}

type workspace struct {
	root           string
	packageManager string
}

func findWorkspace(appDir, library string) (workspace, error) {
	lockDir, manager := findLockfile(appDir)
	installed, ok := findUp(appDir, filepath.Join("node_modules", library, "package.json"))
	if !ok {
		return workspace{}, clierror.New(clierror.DependenciesMissing, "%s is not installed in %s", library, appDir).
			WithHint("run %s install", manager)
	}

	root := appDir
	for _, dir := range []string{lockDir, installed} {
		if len(dir) > 0 && len(dir) < len(root) {
			root = dir
		}
	}
	return workspace{root: root, packageManager: manager}, nil
}

func findLockfile(appDir string) (dir, packageManager string) {
	for _, lock := range []struct{ file, manager string }{
		{"package-lock.json", "npm"},
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"bun.lock", "bun"},
		{"bun.lockb", "bun"},
	} {
		if found, ok := findUp(appDir, lock.file); ok && len(found) > len(dir) {
			dir, packageManager = found, lock.manager
		}
	}
	if packageManager == "" {
		return "", "npm"
	}
	return dir, packageManager
}

func findUp(dir, file string) (string, bool) {
	for ; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
			return dir, true
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
	}
}
