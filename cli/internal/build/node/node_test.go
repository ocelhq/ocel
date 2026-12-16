package node

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/dotocel"
	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

var installedExpress = files{
	"node_modules/express/package.json": `{"main": "index.js"}`,
	"node_modules/express/index.js":     `module.exports = () => "express"`,
	"node_modules/express/unused.md":    "",
}

func buildIn(t *testing.T, appDir string, builder build.Builder) (functionDir string, function buildoutput.Function, log string, err error) {
	t.Helper()
	return buildWith(t, appDir, builder, nil)
}

func buildWith(t *testing.T, appDir string, builder build.Builder, variables map[string]string) (functionDir string, function buildoutput.Function, log string, err error) {
	t.Helper()
	outputDir := dotocel.Output(appDir, "api")
	var out strings.Builder
	ctx := progress.WithObserver(t.Context(), func(e progress.Event) { fmt.Fprintln(&out, e.Text) })
	if err := build.Run(ctx, builder, build.App{Dir: appDir, Variables: variables}, outputDir); err != nil {
		return "", buildoutput.Function{}, out.String(), err
	}
	output, err := buildoutput.Read(outputDir)
	return buildoutput.FunctionDir(outputDir), output.Function, out.String(), err
}

func runHandler(t *testing.T, functionDir string, function buildoutput.Function) string {
	t.Helper()
	isolated := filepath.Join(t.TempDir(), "function")
	if err := os.CopyFS(isolated, os.DirFS(functionDir)); err != nil {
		t.Fatal(err)
	}
	if err := function.CreateLinks(isolated); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", filepath.Join(isolated, function.Handler))
	cmd.Dir = filepath.Join(isolated, function.WorkingDirectory)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestServerUsing(t *testing.T) {
	t.Run("an Express build holds only what the app uses", func(t *testing.T) {
		for name, app := range map[string]files{
			"javascript": {
				"package.json": `{"type": "module"}`,
				"index.js":     `import express from "express"; import { greet } from "./lib/greet.js"; console.log(greet(express()))`,
				"lib/greet.js": `export const greet = (name) => "hello " + name`,
			},
			"typescript as a module": {
				"package.json": `{"type": "module"}`,
				"index.ts":     `import express from "express"; import { greet } from "./lib/greet"; await 0; console.log(greet(express()))`,
				"lib/greet.ts": `export const greet = (name: string): string => "hello " + name`,
			},
			"typescript as commonjs with a path alias": {
				"package.json":  `{}`,
				"tsconfig.json": `{"compilerOptions": {"paths": {"@lib/*": ["./lib/*"]}}}`,
				"index.ts":      `import express = require("express"); import { greet } from "@lib/greet"; console.log(greet((express as any)()), typeof require === "function" ? "" : "no require")`,
				"lib/greet.ts":  `export const greet = (name: string): string => "hello " + name`,
			},
			"written by the build script": {
				"package.json": `{"type": "module", "main": "dist/index.js", "scripts": {"build": "node build.js"}}`,
				"build.js":     `import fs from "node:fs"; fs.mkdirSync("dist"); fs.writeFileSync("dist/index.js", 'import express from "express"; console.log("hello " + express())')`,
				"index.ts":     `import "express"; console.log("the source ran, not the build")`,
			},
		} {
			t.Run(name, func(t *testing.T) {
				maps.Copy(app, installedExpress)
				app["unused.js"] = ""
				dir := writeFiles(t, app)

				functionDir, function, log, err := buildIn(t, dir, ServerUsing("express", []string{"index.js", "index.ts"}))
				if err != nil {
					t.Fatalf("%v\n%s", err, log)
				}
				if got := runHandler(t, functionDir, function); got != "hello express" {
					t.Errorf("got %q, want hello express", got)
				}
				for _, unused := range []string{"unused.js", "node_modules/express/unused.md"} {
					if _, err := os.Stat(filepath.Join(functionDir, unused)); !errors.Is(err, fs.ErrNotExist) {
						t.Errorf("%s is in the function", unused)
					}
				}
			})
		}
	})
	t.Run("a monorepo app keeps its workspace packages", func(t *testing.T) {
		root := writeFiles(t, files{
			"node_modules/express/package.json":                            `{"main": "index.js"}`,
			"node_modules/express/index.js":                                `module.exports = () => "express"`,
			"packages/greet/package.json":                                  `{"name": "greet", "main": "index.ts"}`,
			"packages/greet/index.ts":                                      `import { name } from "only-greet-has-this"; export const greet = (): string => "hello " + name`,
			"apps/api/package.json":                                        `{"type": "module"}`,
			"apps/api/index.ts":                                            `import fs from "node:fs"; import path from "node:path"; import "express"; import { greet } from "greet"; console.log(greet(), fs.readFileSync(path.join(process.cwd(), "data.txt"), "utf8"))`,
			"apps/api/data.txt":                                            "data",
			"packages/greet/node_modules/x/keep":                           "",
			"packages/greet/node_modules/only-greet-has-this/package.json": `{"main": "index.js"}`,
			"packages/greet/node_modules/only-greet-has-this/index.js":     `exports.name = "greet"`,
		})
		if err := os.MkdirAll(filepath.Join(root, "apps/api/node_modules"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../../../packages/greet", filepath.Join(root, "apps/api/node_modules/greet")); err != nil {
			t.Fatal(err)
		}

		functionDir, function, log, err := buildIn(t, filepath.Join(root, "apps/api"), ServerUsing("express", []string{"index.ts"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if function.Handler != "apps/api/index.js" || function.WorkingDirectory != "apps/api" {
			t.Errorf("got %+v", function)
		}
		if got := runHandler(t, functionDir, function); got != "hello greet data" {
			t.Errorf("got %q, want hello greet data", got)
		}
	})
	t.Run("linked packages stay linked in the function", func(t *testing.T) {
		root := writeFiles(t, files{
			"package-lock.json":                 "{}",
			"node_modules/express/package.json": `{"main": "index.js"}`,
			"node_modules/express/index.js":     "",
			"packages/greet/package.json":       `{"main": "index.js"}`,
			"packages/greet/index.js":           `exports.greet = "hello"`,
			"packages/name/package.json":        `{"main": "index.js"}`,
			"packages/name/index.js":            `exports.name = "link"`,
			"apps/api/package.json":             "{}",
			"apps/api/node_modules/.keep":       "",
			"apps/api/index.js":                 `require("express"); console.log(require("greet").greet, require("name").name)`,
		})
		for name, target := range map[string]string{"greet": "../../../packages/greet", "name": filepath.Join(root, "packages/name")} {
			if err := os.Symlink(target, filepath.Join(root, "apps/api/node_modules", name)); err != nil {
				t.Fatal(err)
			}
		}
		functionDir, function, log, err := buildIn(t, filepath.Join(root, "apps/api"), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		want := map[string]string{"apps/api/node_modules/greet": "../../../packages/greet", "apps/api/node_modules/name": "../../../packages/name"}
		if !maps.Equal(function.Links, want) {
			t.Errorf("links = %v, want %v", function.Links, want)
		}
		if got := runHandler(t, functionDir, function); got != "hello link" {
			t.Errorf("got %q, want hello link", got)
		}
	})
	t.Run("files outside the project are left out", func(t *testing.T) {
		app := files{"index.js": `const fs = require("fs"); require("express"); fs.existsSync("/usr/bin/env"); console.log("ok")`}
		maps.Copy(app, installedExpress)
		functionDir, function, _, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatal(err)
		}
		if entries, _ := os.ReadDir(functionDir); len(entries) != 3 || function.Handler != "index.js" {
			t.Errorf("the function holds %v and runs %s", entries, function.Handler)
		}
	})
	t.Run("Ocel's own files are left out", func(t *testing.T) {
		app := files{
			"index.js": `const path = require("path"); const fs = require("fs"); require("express"); console.log(fs.existsSync(path.join(__dirname, ".ocel/runs/1/ocel.log")))`,
		}
		maps.Copy(app, installedExpress)
		appDir := writeFiles(t, app)
		log := filepath.Join(dotocel.Runs(appDir), "1", "ocel.log")
		if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(log, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		functionDir, function, _, err := buildIn(t, appDir, ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatal(err)
		}
		if got := runHandler(t, functionDir, function); got != "false" {
			t.Errorf("the function holds the run log")
		}
	})
	t.Run("a dynamic path that traces the whole app warns once and leaves out private files", func(t *testing.T) {
		app := files{
			"package.json":            `{"type":"module"}`,
			"index.js":                `import "express"; import "./plugins/uploads.js"`,
			"plugins/uploads.js":      `import path from "node:path"; export function dir(config) { return path.join(import.meta.dirname, "..", config.uploads, config.tasks) }`,
			"uploads/tasks/image.png": "image",
			".gitignore":              "",
			".github/data.json":       "{}",
		}
		private := []string{
			".git/HEAD", ".hg/store/data", ".svn/entries", ".git-credentials", ".netrc", "_netrc",
			".npmrc", ".pnpmrc", ".yarnrc", ".yarnrc.yml", "bunfig.toml", ".bunfig.toml",
			"nested/.git", "nested/.NPMRC", "nested/.yarnrc.local",
		}
		for _, name := range private {
			app[name] = "private"
		}
		maps.Copy(app, installedExpress)
		functionDir, _, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		for _, name := range private {
			if _, err := os.Lstat(filepath.Join(functionDir, name)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s is in the function", name)
			}
		}
		for _, name := range []string{"uploads/tasks/image.png", ".gitignore", ".github/data.json"} {
			if _, err := os.Stat(filepath.Join(functionDir, name)); err != nil {
				t.Error(err)
			}
		}
		if strings.Count(log, "entire app directory") != 1 {
			t.Errorf("expected one warning about the entire app directory:\n%s", log)
		}
	})
	t.Run("a whole-app scan skips root tooling configs and keeps runtime assets", func(t *testing.T) {
		root := writeFiles(t, files{
			"apps/api/index.js":                 `require("express"); require("./plugins/uploads"); exports.load = name => require("./" + name)`,
			"apps/api/plugins/uploads.js":       `const path = require("node:path"); exports.dir = config => path.join(__dirname, "..", config.uploads, config.tasks)`,
			"apps/api/eslint.config.js":         `require("lint-only")`,
			"apps/api/vitest.config.ts":         `import "lint-only"`,
			"apps/api/prettier.config.mjs":      `import "lint-only"`,
			"apps/api/jest.config.cjs":          `require("lint-only")`,
			"apps/api/migrations/001.sql":       strings.Repeat("select 1;\n", 10_000),
			"apps/api/views/eslint.config.js":   "",
			"apps/api/app.config.js":            "",
			"node_modules/express/package.json": `{"main":"index.js"}`,
			"node_modules/express/index.js":     "",
			"node_modules/lint-only/index.js":   "",
		})
		functionDir, _, log, err := buildIn(t, filepath.Join(root, "apps/api"), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		for _, name := range []string{"apps/api/eslint.config.js", "apps/api/vitest.config.ts", "apps/api/prettier.config.mjs", "apps/api/jest.config.cjs", "node_modules/lint-only"} {
			if _, err := os.Stat(filepath.Join(functionDir, name)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s is in the function", name)
			}
		}
		for _, name := range []string{"apps/api/migrations/001.sql", "apps/api/views/eslint.config.js", "apps/api/app.config.js"} {
			if _, err := os.Stat(filepath.Join(functionDir, name)); err != nil {
				t.Error(err)
			}
		}
		if !strings.Contains(log, "entire app directory (7 files, 0.1 MB)") || strings.Count(log, "entire app directory") != 1 {
			t.Errorf("expected one warning with the trace size:\n%s", log)
		}
	})
	t.Run("without a whole-app scan an imported tooling config is available at runtime", func(t *testing.T) {
		app := files{
			"index.js":        `require("express"); console.log(require("./jest.config.cjs"))`,
			"jest.config.cjs": `module.exports = "loaded"`,
		}
		maps.Copy(app, installedExpress)
		functionDir, function, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, functionDir, function); got != "loaded" {
			t.Errorf("got %q, want loaded", got)
		}
	})
	t.Run("tracing a dependency directory keeps its assets without credentials or an app-wide warning", func(t *testing.T) {
		root := writeFiles(t, files{
			"apps/api/index.js":                    `require("express")`,
			"node_modules/express/package.json":    `{"main":"index.js"}`,
			"node_modules/express/index.js":        `require("node:fs").readdirSync(__dirname)`,
			"node_modules/express/.npmrc":          "private",
			"node_modules/express/public/icon.png": "icon",
		})
		functionDir, _, log, err := buildIn(t, filepath.Join(root, "apps/api"), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if _, err := os.Stat(filepath.Join(functionDir, "node_modules/express/public/icon.png")); err != nil {
			t.Error(err)
		}
		if _, err := os.Lstat(filepath.Join(functionDir, "node_modules/express/.npmrc")); !errors.Is(err, fs.ErrNotExist) {
			t.Error("the dependency's .npmrc is in the function")
		}
		if strings.Contains(log, "entire app directory") {
			t.Errorf("unexpected warning about the entire app directory:\n%s", log)
		}
	})
	t.Run("static files are left out with a warning", func(t *testing.T) {
		app := files{
			"index.js":          `const path = require("path"); const fs = require("fs"); require("express"); fs.existsSync(path.join(__dirname, "public")); console.log("ok")`,
			"public/index.html": "",
		}
		maps.Copy(app, installedExpress)
		functionDir, _, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(functionDir, "public")); !errors.Is(err, fs.ErrNotExist) {
			t.Error("public is in the function")
		}
		if !strings.Contains(log, "public/ left out") {
			t.Errorf("the log does not say public/ is left out:\n%s", log)
		}
	})
	t.Run("libsql resolves its Linux package in the isolated function without a traced addon", func(t *testing.T) {
		app := files{
			".npmrc":                           "registry=" + serveRegistry(t, map[string]string{"@libsql/linux-arm64-gnu": "1.0.0"}),
			"index.js":                         `require("express"); console.log(require("libsql"))`,
			"node_modules/libsql/package.json": `{"main":"index.js","optionalDependencies":{"@libsql/darwin-arm64":"1.0.0","@libsql/linux-arm64-gnu":"1.0.0"}}`,
			"node_modules/libsql/index.js":     `module.exports = require("node:fs").readFileSync(require.resolve("@libsql/linux-arm64-gnu/lib/binary"),"utf8")`,
		}
		maps.Copy(app, installedExpress)
		t.Setenv("npm_config_cache", t.TempDir())
		dir, function, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, dir, function); got != "arm64" {
			t.Errorf("got %q, want arm64", got)
		}
	})
	t.Run("a worker without a native addon is replaced with an executable Linux worker", func(t *testing.T) {
		const target = "@next/safe-image-optimization-linux-arm64-gnu"
		app := files{
			".npmrc":   "registry=" + serveRegistry(t, map[string]string{target: "1.0.0"}),
			"index.js": `require("express"); require("@next/safe-image-optimization")`,
			"node_modules/@next/safe-image-optimization/package.json":              `{"main":"index.js","optionalDependencies":{"@next/safe-image-optimization-darwin-arm64":"1.0.0","@next/safe-image-optimization-linux-arm64-gnu":"1.0.0"}}`,
			"node_modules/@next/safe-image-optimization/index.js":                  `require("@next/safe-image-optimization-darwin-arm64")`,
			"node_modules/@next/safe-image-optimization-darwin-arm64/package.json": `{"main":"worker"}`,
			"node_modules/@next/safe-image-optimization-darwin-arm64/worker":       "",
		}
		maps.Copy(app, installedExpress)
		t.Setenv("npm_config_cache", t.TempDir())
		dir, _, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		info, err := os.Stat(filepath.Join(dir, "node_modules/@next/safe-image-optimization/node_modules", target, "lib/binary"))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			t.Errorf("worker mode %v", info.Mode())
		}
		if _, err := os.Stat(filepath.Join(dir, "node_modules/@next/safe-image-optimization-darwin-arm64")); !os.IsNotExist(err) {
			t.Errorf("host worker directory: %v", err)
		}
	})
	t.Run("prebuilt native code is swapped for Linux arm64", func(t *testing.T) {
		app := files{
			".npmrc":                          "registry=" + serveRegistry(t, map[string]string{"@img/sharp-linux-arm64": "1.2.3", "@img/sharp-libvips-linux-arm64": "4.5.6"}),
			"index.js":                        `require("express"); require("sharp")`,
			"node_modules/sharp/package.json": `{"main": "index.js", "optionalDependencies": {"@img/sharp-darwin-x64": "1.2.3", "@img/sharp-libvips-darwin-x64": "4.5.6", "@img/sharp-linux-arm64": "1.2.3", "@img/sharp-linuxmusl-arm64": "1.2.3", "@img/sharp-libvips-linux-arm64": "4.5.6"}}`,
			"node_modules/sharp/index.js":     `require("@img/sharp-darwin-x64"); require("@img/sharp-libvips-darwin-x64"); require("@img/colour")`,
			"node_modules/@img/sharp-darwin-x64/package.json":         `{"main": "sharp.node"}`,
			"node_modules/@img/sharp-darwin-x64/sharp.node":           "not elf",
			"node_modules/@img/sharp-libvips-darwin-x64/package.json": `{"main": "index.js"}`,
			"node_modules/@img/sharp-libvips-darwin-x64/index.js":     "",
			"node_modules/@img/colour/package.json":                   `{"main": "index.js"}`,
			"node_modules/@img/colour/index.js":                       "",
		}
		maps.Copy(app, installedExpress)
		t.Setenv("npm_config_cache", t.TempDir())
		functionDir, _, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		for path, want := range map[string]bool{
			"node_modules/sharp/node_modules/@img/sharp-linux-arm64/lib/binary":         true,
			"node_modules/sharp/node_modules/@img/sharp-libvips-linux-arm64/lib/binary": true,
			"node_modules/@img/colour/index.js":                                         true,
			"node_modules/@img/sharp-darwin-x64/sharp.node":                             false,
			"node_modules/@img/sharp-libvips-darwin-x64/index.js":                       false,
		} {
			if _, err := os.Stat(filepath.Join(functionDir, path)); (err == nil) != want {
				t.Errorf("%s is in the function: %t, want %t", path, err == nil, want)
			}
		}
	})
}

func TestServer(t *testing.T) {
	t.Run("builds a server without a framework", func(t *testing.T) {
		dir := writeFiles(t, files{
			"package.json":                    `{"dependencies": {"polka": "1"}, "scripts": {"build": "node build.js", "start": "node dist/main.js"}}`,
			"build.js":                        `const fs = require("fs"); fs.mkdirSync("dist"); fs.writeFileSync("dist/main.js", 'console.log("hello " + require("polka")())')`,
			"node_modules/polka/package.json": `{"main": "index.js"}`,
			"node_modules/polka/index.js":     `module.exports = () => "polka"`,
		})
		functionDir, function, log, err := buildIn(t, dir, Server([]string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, functionDir, function); got != "hello polka" {
			t.Errorf("got %q, want hello polka", got)
		}
	})
}

func serveRegistry(t *testing.T, packages map[string]string) string {
	t.Helper()
	var registry *httptest.Server
	registry = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, isArchive := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".tgz")
		version, ok := packages[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		manifest := fmt.Sprintf(`{"name": %q, "version": %q, "dist": {"tarball": "%s/%s.tgz"}}`, name, version, registry.URL, name)
		if !isArchive {
			fmt.Fprintf(w, `{"name": %q, "dist-tags": {"latest": %q}, "versions": {%q: %s}}`, name, version, version, manifest)
			return
		}
		zipped := gzip.NewWriter(w)
		archive := tar.NewWriter(zipped)
		for path, content := range map[string]string{"package/package.json": manifest, "package/lib/binary": "arm64"} {
			mode := int64(0o644)
			if path == "package/lib/binary" {
				mode = 0o755
			}
			if err := archive.WriteHeader(&tar.Header{Name: path, Mode: mode, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
				t.Error(err)
			}
			if _, err := archive.Write([]byte(content)); err != nil {
				t.Error(err)
			}
		}
		if err := errors.Join(archive.Close(), zipped.Close()); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(registry.Close)
	return registry.URL
}

func TestBuilder_Build(t *testing.T) {
	t.Run("refuses", func(t *testing.T) {
		for name, tc := range map[string]struct {
			files   files
			builder build.Builder
			code    failure.Code
			hint    string
		}{
			"an app without its dependencies": {
				files{"index.js": "", "pnpm-lock.yaml": ""}, ServerUsing("express", nil), failure.DependenciesMissing, "run pnpm install",
			},
			"an app without one of its dependencies": {
				files{"package.json": `{"dependencies": {"polka": "1"}}`, "server.js": ""}, Server([]string{"server.js"}), failure.DependenciesMissing, "run npm install",
			},
			"a failing build script": {
				files{"package.json": `{"scripts": {"build": "exit 1"}}`, "node_modules/express/package.json": "{}"}, ServerUsing("express", nil), failure.BuildFailed, buildHint,
			},
			"the entrypoint is inside Git metadata": {
				files{"package.json": `{"main":".git/server.js"}`, ".git/server.js": ""}, Server(nil), failure.BuildFailed, buildHint,
			},
			"typescript that does not parse": {
				files{"index.ts": `import "express"; const = 1`, "node_modules/express/package.json": "{}"}, ServerUsing("express", []string{"index.ts"}), failure.BuildFailed, buildHint,
			},
			"nest typescript nobody compiled": {
				files{"package.json": `{"scripts": {"start": "ts-node src/main.ts"}}`, "src/main.ts": "", "node_modules/@nestjs/core/package.json": "{}"}, Nest(), failure.EntrypointNotFound, "add a \"build\" script",
			},
			"native code compiled on this machine": {
				files{
					"index.js": `require("express"); require("bcrypt")`, "node_modules/express/package.json": "{}",
					"node_modules/bcrypt/package.json": `{"main": "build/Release/bcrypt.node"}`, "node_modules/bcrypt/build/Release/bcrypt.node": "not elf",
				}, ServerUsing("express", []string{"index.js"}), failure.NativeModuleIncompatible, "bcrypt was compiled on this machine",
			},
		} {
			t.Run(name, func(t *testing.T) {
				_, _, log, err := buildIn(t, writeFiles(t, tc.files), tc.builder)
				var coded *failure.Error
				if !errors.As(err, &coded) || coded.Code != tc.code || !strings.HasPrefix(coded.Hint, tc.hint) {
					t.Errorf("got %#v, want code %s and hint %q; log:\n%s", err, tc.code, tc.hint, log)
				}
			})
		}
	})
}
