package node

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

const buildHint = "fix the error above, then deploy again"

func requireInstalled(program string) error {
	if _, err := exec.LookPath(program); err != nil {
		if program != "node" && program != "npm" {
			return failure.New(failure.DependenciesMissing, "%s is not installed", program).WithHint("install %s and make sure it's on your PATH", program)
		}
		return failure.New(failure.NodeMissing, "%s is not installed", program).WithHint("install Node.js 24 from https://nodejs.org")
	}
	return nil
}

func runBuildScript(ctx context.Context, in build.Input, manager string, extra ...string) (err error) {
	ctx, end := progress.Start(ctx, "%s run build", manager)
	defer end(&err)
	if err := requireInstalled(manager); err != nil {
		return err
	}
	env := os.Environ()
	for name, value := range in.Variables {
		env = append(env, name+"="+value)
	}
	output := progress.NewOutput(ctx)
	err = process.Run(ctx, process.Command{Args: []string{manager, "run", "build"}, Dir: in.AppDir, Env: append(env, extra...), Stdout: output, Stderr: output})
	printed := output.Finish()
	if err != nil {
		return failure.New(failure.BuildFailed, "%s run build failed", manager).WithHint(buildHint).WithOutput(printed).WithCause(err)
	}
	return nil
}

type workspace struct {
	root    string
	manager string
}

func findWorkspace(appDir string, packages ...string) (workspace, error) {
	ws, err := detectWorkspace(appDir)
	if err != nil {
		return workspace{}, err
	}
	for _, name := range packages {
		installed, ok := findUp(appDir, filepath.Join("node_modules", name, "package.json"))
		if !ok {
			return workspace{}, failure.New(failure.DependenciesMissing, "%s is not installed in %s", name, appDir).
				WithHint("run %s install", ws.manager)
		}
		if len(installed) < len(ws.root) {
			ws.root = installed
		}
	}
	return ws, nil
}

func detectWorkspace(appDir string) (workspace, error) {
	var manager string
	for dir := appDir; ; dir = filepath.Dir(dir) {
		files := source.Dir{Path: dir}
		lock := lockfileManager(files)
		if manager == "" {
			var err error
			manager, err = declaredManager(files, dir == appDir || lock != "")
			if err != nil {
				return workspace{}, err
			}
		}
		if lock != "" {
			return workspace{root: dir, manager: cmp.Or(manager, lock)}, nil
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil || filepath.Dir(dir) == dir {
			return workspace{root: appDir, manager: cmp.Or(manager, "npm")}, nil
		}
	}
}

func declaredManager(dir source.Dir, appOrLockfile bool) (string, error) {
	var pkg struct {
		PackageManager json.RawMessage `json:"packageManager"`
		Workspaces     json.RawMessage `json:"workspaces"`
	}
	path := filepath.Join(dir.Path, "package.json")
	if err := readJSON(path, &pkg); err != nil {
		if errors.Is(err, fs.ErrNotExist) || !appOrLockfile {
			return "", nil
		}
		return "", failure.New(failure.InvalidConfig, "can't read %s", path).WithHint("fix the JSON in it").WithCause(err)
	}
	if pkg.PackageManager == nil || (!appOrLockfile && pkg.Workspaces == nil && !dir.Has("pnpm-workspace.yaml")) {
		return "", nil
	}
	var declaration string
	if json.Unmarshal(pkg.PackageManager, &declaration) == nil {
		manager, _, _ := strings.Cut(declaration, "@")
		switch manager {
		case "npm", "pnpm", "yarn", "bun":
			return manager, nil
		}
	}
	return "", failure.New(failure.InvalidConfig, "unsupported packageManager in %s", path).
		WithHint("set packageManager to npm, pnpm, yarn or bun with its version")
}

func lockfileManager(dir source.Dir) string {
	for _, lock := range []struct{ file, manager string }{
		{"package-lock.json", "npm"},
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"bun.lock", "bun"},
		{"bun.lockb", "bun"},
	} {
		if dir.Has(lock.file) {
			return lock.manager
		}
	}
	return ""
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
