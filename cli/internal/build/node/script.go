package node

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

const buildHint = "fix the error above, then deploy again"

func requireInstalled(program string) error {
	if _, err := exec.LookPath(program); err != nil {
		return failure.New(failure.NodeMissing, "%s is not installed", program).WithHint("install Node.js 24 from https://nodejs.org")
	}
	return nil
}

func runBuildScript(ctx context.Context, dir string) (err error) {
	ctx, end := progress.Start(ctx, "npm run build")
	defer end(&err)
	if err := requireInstalled("npm"); err != nil {
		return err
	}
	cmd := exec.Command("npm", "run", "build")
	cmd.Dir = dir
	cmd.Env = os.Environ()
	output := progress.NewOutput(ctx)
	cmd.Stdout, cmd.Stderr = output, output
	err = process.Run(ctx, cmd)
	printed := output.Finish()
	if err != nil {
		return failure.New(failure.BuildFailed, "npm run build failed").WithHint(buildHint).WithOutput(printed).WithCause(err)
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
		return workspace{}, failure.New(failure.DependenciesMissing, "%s is not installed in %s", library, appDir).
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
