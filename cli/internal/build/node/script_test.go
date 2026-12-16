package node

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/failure"
)

func TestNest(t *testing.T) {
	t.Run("A workspace runs pnpm in the app directory with its build variables.", func(t *testing.T) {
		root := writeFiles(t, files{
			"pnpm-workspace.yaml":                             "packages: ['apps/*']\nverifyDepsBeforeRun: false\n",
			"pnpm-lock.yaml":                                  "",
			"apps/api/dist/main.js":                           "",
			"apps/api/package.json":                           `{"name": "api", "scripts": {"build": "node build.js"}}`,
			"apps/api/build.js":                               `console.log(process.env.npm_config_user_agent.split("/")[0], process.env.MESSAGE)`,
			"apps/api/node_modules/@nestjs/core/package.json": "{}",
		})
		app := filepath.Join(root, "apps/api")
		_, _, log, err := buildWith(t, app, Nest(), map[string]string{"MESSAGE": "from-env"})
		if err != nil || !strings.Contains(log, "pnpm run build") || !strings.Contains(log, "pnpm from-env") {
			t.Fatalf("build error: %v\n%s", err, log)
		}
	})
	t.Run("A missing manager gives installation advice for that manager.", func(t *testing.T) {
		app := writeFiles(t, files{
			"package.json":                           `{"packageManager": "yarn@4.1.1", "scripts": {"build": "nest build"}}`,
			"node_modules/@nestjs/core/package.json": "{}",
		})
		t.Setenv("PATH", t.TempDir())
		_, _, _, err := buildIn(t, app, Nest())
		var refusal *failure.Error
		if !errors.As(err, &refusal) || !strings.Contains(refusal.Message, "yarn") || !strings.Contains(refusal.Hint, "yarn") {
			t.Fatalf("got %#v, want a missing yarn error and hint", err)
		}
	})
}

func TestDetectWorkspace(t *testing.T) {
	for name, tc := range map[string]struct {
		files   files
		manager string
		root    string
	}{
		"A package lock selects npm.": {
			files{"package-lock.json": ""}, "npm", ".",
		},
		"The app declaration overrides the workspace declaration and lockfile.": {
			files{"apps/api/package.json": `{"packageManager":"yarn@4.1.1+sha512.xyz"}`, "package.json": `{"packageManager":"pnpm@9.12.3"}`, "package-lock.json": ""}, "yarn", ".",
		},
		"The workspace declaration takes precedence over its lockfile.": {
			files{"package.json": `{"packageManager":"pnpm@9.12.3"}`, "package-lock.json": ""}, "pnpm", ".",
		},
		"A workspace without a lockfile can declare a manager.": {
			files{"package.json": `{"workspaces":["apps/*"],"packageManager":"bun@1.3.0"}`}, "bun", "apps/api",
		},
		"A nested workspace without a manager or lockfile inherits the enclosing lockfile.": {
			files{"apps/package.json": `{"workspaces":["api"]}`, "yarn.lock": ""}, "yarn", ".",
		},
		"The closest lockfile wins over an outer project's declaration.": {
			files{"apps/api/bun.lock": "", "package.json": `{"packageManager":"yarn@4.0.0"}`, "yarn.lock": ""}, "bun", "apps/api",
		},
		"Legacy Bun lockfiles select Bun.": {
			files{"apps/api/bun.lockb": ""}, "bun", "apps/api",
		},
		"An unrelated parent package cannot select the manager.": {
			files{"package.json": `{"packageManager":"bun"}`}, "npm", "apps/api",
		},
		"A lockfile outside the repository is ignored.": {
			files{"pnpm-lock.yaml": "", "apps/.git/config": ""}, "npm", "apps/api",
		},
	} {
		t.Run(name, func(t *testing.T) {
			tc.files["apps/api/index.js"] = ""
			tc.files[".git/config"] = ""
			root := writeFiles(t, tc.files)
			ws, err := detectWorkspace(filepath.Join(root, "apps/api"))
			want := workspace{root: filepath.Join(root, tc.root), manager: tc.manager}
			if err != nil || ws != want {
				t.Fatalf("got %+v, %v, want %+v", ws, err, want)
			}
		})
	}
	t.Run("An invalid declaration cannot supply an arbitrary build command.", func(t *testing.T) {
		for _, manifest := range []string{`{"packageManager":"./custom-program"}`, `{"packageManager":42}`} {
			dir := writeFiles(t, files{"package.json": manifest})
			_, err := detectWorkspace(dir)
			var refusal *failure.Error
			if !errors.As(err, &refusal) || refusal.Code != failure.InvalidConfig {
				t.Fatalf("got %#v for %s, want invalid_config", err, manifest)
			}
		}
	})
}

func TestFindWorkspace(t *testing.T) {
	t.Run("A missing dependency suggests installing with the selected manager.", func(t *testing.T) {
		root := writeFiles(t, files{
			"package.json":          `{"packageManager":"pnpm@9.12.3"}`,
			"package-lock.json":     "",
			"apps/api/package.json": "{}",
		})
		_, err := findWorkspace(filepath.Join(root, "apps/api"), "missing-dependency")
		var refusal *failure.Error
		if !errors.As(err, &refusal) || refusal.Code != failure.DependenciesMissing || refusal.Hint != "run pnpm install" {
			t.Fatalf("got %#v, want a pnpm install hint", err)
		}
	})
}
