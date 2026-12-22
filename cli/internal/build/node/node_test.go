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
	"slices"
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
	t.Run("a missing optional import can fall back at runtime", func(t *testing.T) {
		for _, entry := range []string{"index.js", "index.ts"} {
			app := files{entry: `try { require("optional-driver") } catch { console.log("fallback") }`, "package.json": fmt.Sprintf(`{"main":%q}`, entry)}
			dir, fn, log, err := buildIn(t, writeFiles(t, app), Server(nil))
			if err != nil {
				t.Fatalf("%s: %v\n%s", entry, err, log)
			}
			if got := runHandler(t, dir, fn); got != "fallback" {
				t.Errorf("%s: got %q", entry, got)
			}
		}
	})
	t.Run("an ESM-only dependency runs in a CommonJS bundle without node_modules", func(t *testing.T) {
		app := files{
			"index.ts":                          `import express from "express";console.log(express())`,
			"node_modules/express/package.json": `{"type":"module","exports":"./index.js"}`,
			"node_modules/express/index.js":     `export default () => "bundled"`,
		}
		dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.ts"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if _, err := os.Stat(filepath.Join(dir, "node_modules")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("unexpected node_modules: %v", err)
		}
		if got := runHandler(t, dir, fn); got != "bundled" {
			t.Error(got)
		}
	})
	t.Run("a TypeScript bundle keeps a template read from node_modules", func(t *testing.T) {
		app := files{
			"index.ts": `import express from "express"; import fs from "node:fs"; import path from "node:path";
				console.log(express(), fs.readFileSync(path.join(process.cwd(), "node_modules/views/page.txt"), "utf8"),
					fs.readFileSync(path.join(__dirname, "node_modules", "views", "layout.txt"), "utf8"))`,
			"node_modules/views/page.txt":   "template",
			"node_modules/views/layout.txt": "layout",
		}
		maps.Copy(app, installedExpress)
		dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.ts"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, dir, fn); got != "express template layout" {
			t.Error(got)
		}
	})
	t.Run("a bundled server can read a dependency asset by its resolved path", func(t *testing.T) {
		for _, entry := range []string{"index.cts", "index.mts"} {
			app := files{
				entry: `import express from "express"; import fs from "node:fs";
					console.log(express(), fs.readFileSync(require.resolve("asset-pkg/template.txt"), "utf8"))`,
				"node_modules/asset-pkg/template.txt": "template",
			}
			maps.Copy(app, installedExpress)
			dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{entry}))
			if err != nil {
				t.Fatalf("%s: %v\n%s", entry, err, log)
			}
			if got := runHandler(t, dir, fn); got != "express template" {
				t.Errorf("%s: got %q", entry, got)
			}
		}
	})
	t.Run("ES modules can declare their own CommonJS globals and helper names", func(t *testing.T) {
		app := files{
			"index.mts": `import express from "express";
				const __dirname = "dir", __filename = "file", require = () => "app";
				const __ocelRequire = "require", __ocelPath = "path", globalThis = { name: "local" };
				console.log(express(), __dirname, __filename, require(), __ocelRequire, __ocelPath, globalThis.name)`,
			"node_modules/express/package.json": `{"main":"index.js"}`,
			"node_modules/express/index.js":     `module.exports = () => require("node:path").relative(__dirname, __filename)`,
		}
		dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.mts"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, dir, fn); got != "index.mjs dir file app require path local" {
			t.Error(got)
		}
	})
	t.Run("a local TypeScript alias named after an external package stays bundled", func(t *testing.T) {
		app := files{
			"index.ts":      `import express from "express"; import logger from "pino"; console.log(express(), logger)`,
			"tsconfig.json": `{"compilerOptions":{"paths":{"pino":["./logger.ts"]}}}`,
			"logger.ts":     `export default "local"`,
		}
		maps.Copy(app, installedExpress)
		dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.ts"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, dir, fn); got != "express local" {
			t.Error(got)
		}
	})
	t.Run("the bundle uses the external version its importer resolved and includes a dynamic transport", func(t *testing.T) {
		t.Setenv("npm_config_cache", t.TempDir())
		app := files{
			".npmrc":                           "registry=" + serveRegistry(t, map[string]string{"libsql": "1.2.3", "@libsql/linux-arm64-gnu": "1.2.3", "@tools/transport": "2.0.0"}),
			"package.json":                     `{"type":"module","ocel":{"external":["@tools/transport"]}}`,
			"index.ts":                         `import client from "client";const target = process.env.TRANSPORT || "@tools/transport"; console.log(client(), require(target))`,
			"node_modules/client/package.json": `{"main":"index.js"}`,
			"node_modules/client/index.js":     `module.exports = () => require("libsql")`,
			"node_modules/client/node_modules/libsql/package.json": `{"name":"libsql","version":"1.2.3","main":"index.js"}`,
			"node_modules/client/node_modules/libsql/index.js":     `throw Error("host loader")`,
			"node_modules/libsql/package.json":                     `{"name":"libsql","version":"2.0.0"}`,
			"node_modules/@tools/transport/package.json":           `{"name":"@tools/transport","version":"2.0.0"}`,
		}
		appDir := writeFiles(t, app)
		for _, cached := range []bool{false, true} {
			if cached {
				t.Setenv("npm_config_cache", t.TempDir())
				t.Setenv("npm_config_offline", "true")
			}
			dir, fn, log, err := buildIn(t, appDir, ServerUsing("client", []string{"index.ts"}))
			if err != nil {
				t.Fatalf("cached=%t: %v\n%s", cached, err, log)
			}
			if got := runHandler(t, dir, fn); got != "arm64 2.0.0" {
				t.Errorf("got %s", got)
			}
			for _, file := range []string{"node_modules/client", "node_modules/.package-lock.json", ".npmrc"} {
				if _, err := os.Stat(filepath.Join(dir, file)); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("unexpected %s: %v", file, err)
				}
			}
		}
	})
	t.Run("a traced external leaves out its hoisted native loader and keeps the app's own imports", func(t *testing.T) {
		t.Setenv("npm_config_cache", t.TempDir())
		app := files{
			".npmrc":                                   "registry=" + serveRegistry(t, map[string]string{"my-native": "1.2.3"}),
			"package.json":                             `{"ocel":{"external":["my-native"]}}`,
			"index.js":                                 `require("express"); console.log(require("my-native"), require("shared"))`,
			"node_modules/my-native/package.json":      `{"name":"my-native","version":"1.2.3"}`,
			"node_modules/my-native/index.js":          `require("binding-loader"); require("shared")`,
			"node_modules/binding-loader/index.js":     `require("./binding.node")`,
			"node_modules/binding-loader/binding.node": "host",
			"node_modules/shared/index.js":             `module.exports = "shared"`,
		}
		maps.Copy(app, installedExpress)
		dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if _, err := os.Stat(filepath.Join(dir, "node_modules/binding-loader")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("unexpected host loader: %v", err)
		}
		if got := runHandler(t, dir, fn); got != "1.2.3 shared" {
			t.Error(got)
		}
	})
	for _, entry := range []string{"index.js", "index.ts"} {
		t.Run(entry+" loads the target binding when only the host binding is installed", func(t *testing.T) {
			t.Setenv("npm_config_cache", t.TempDir())
			app := files{
				".npmrc":                           "registry=" + serveRegistry(t, map[string]string{"driver": "1.2.3", "@driver/linux-arm64": "1.2.3"}),
				entry:                              `require("express"); console.log(require("driver"))`,
				"node_modules/driver/package.json": `{"name":"driver","version":"1.2.3","optionalDependencies":{"@driver/linux-x64":"1.2.3","@driver/linux-arm64":"1.2.3"}}`,
				"node_modules/driver/index.js":     `module.exports = process.arch === "arm64" ? require("@driver/linux-arm64") : require("@driver/linux-x64")`,
				"node_modules/@driver/linux-x64/package.json": `{"name":"@driver/linux-x64","version":"1.2.3","main":"binding.node","os":["linux"],"cpu":["x64"]}`,
				"node_modules/@driver/linux-x64/binding.node": "host",
			}
			maps.Copy(app, installedExpress)
			dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{entry}))
			if err != nil {
				t.Fatalf("%v\n%s", err, log)
			}
			if got := runHandler(t, dir, fn); got != "arm64" {
				t.Error(got)
			}
			if _, err := os.Stat(filepath.Join(dir, "node_modules/@driver/linux-x64")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("unexpected host binding: %v", err)
			}
		})
	}
	t.Run("a compatible binding is available to both its loader and a direct import", func(t *testing.T) {
		t.Setenv("npm_config_cache", t.TempDir())
		app := files{
			".npmrc":                           "registry=" + serveRegistry(t, map[string]string{"driver": "1.2.3", "@driver/linux-arm64": "1.2.3"}),
			"index.js":                         `require("express"); console.log(require("driver"), require("@driver/linux-arm64"))`,
			"node_modules/driver/package.json": `{"name":"driver","version":"1.2.3","optionalDependencies":{"@driver/linux-arm64":"1.2.3"}}`,
			"node_modules/driver/index.js":     `module.exports = require("@driver/linux-arm64")`,
			"node_modules/@driver/linux-arm64/package.json": `{"name":"@driver/linux-arm64","version":"1.2.3","main":"binding.node","os":["linux"],"cpu":["arm64"]}`,
			"node_modules/@driver/linux-arm64/binding.node": "host",
		}
		maps.Copy(app, installedExpress)
		dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, dir, fn); got != "arm64 arm64" {
			t.Error(got)
		}
	})
	t.Run("a directly imported Linux arm64 binding is available to the server", func(t *testing.T) {
		t.Setenv("npm_config_cache", t.TempDir())
		const name = "@node-rs/bcrypt-linux-arm64-gnu"
		app := files{
			".npmrc":                                 "registry=" + serveRegistry(t, map[string]string{name: "1.2.3"}),
			"index.js":                               `require("express"); console.log(require("@node-rs/bcrypt-linux-arm64-gnu"))`,
			"node_modules/" + name + "/package.json": `{"name":"@node-rs/bcrypt-linux-arm64-gnu","version":"1.2.3","main":"binding.node"}`,
			"node_modules/" + name + "/binding.node": "host",
		}
		maps.Copy(app, installedExpress)
		dir, fn, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, dir, fn); got != "1.2.3" {
			t.Error(got)
		}
	})
	t.Run("a traced worker is installed for Linux and keeps its execute bit", func(t *testing.T) {
		const name = "@next/safe-image-optimization"
		const worker = name + "-linux-arm64-gnu"
		t.Setenv("npm_config_cache", t.TempDir())
		app := files{
			".npmrc":                                 "registry=" + serveRegistry(t, map[string]string{name: "1.2.3", worker: "1.2.3"}),
			"index.js":                               `require("express");require("@next/safe-image-optimization");try{require("fsevents")}catch{}`,
			"node_modules/" + name + "/package.json": `{"name":"@next/safe-image-optimization","main":"index.js","version":"1.2.3"}`,
			"node_modules/" + name + "/index.js":     `require("@next/safe-image-optimization-win32-x64-msvc");require("native-worker")`,
			"node_modules/" + name + "/node_modules/native-worker/index.js":  `require("./host.node")`,
			"node_modules/" + name + "/node_modules/native-worker/host.node": "host",
			"node_modules/" + name + "-win32-x64-msvc/index.js":              "",
			"node_modules/fsevents/package.json":                             `{"main":"fsevents.node"}`,
			"node_modules/fsevents/fsevents.node":                            "macOS",
		}
		maps.Copy(app, installedExpress)
		dir, _, log, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		info, err := os.Stat(filepath.Join(dir, "node_modules", name, "node_modules", worker, "lib/binary"))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			t.Errorf("worker mode %v", info.Mode())
		}
		for _, host := range []string{"fsevents", name + "-win32-x64-msvc", name + "/node_modules/native-worker"} {
			if _, err := os.Stat(filepath.Join(dir, "node_modules", host)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("unexpected %s: %v", host, err)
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

func serveRegistry(t *testing.T, packages map[string]string, unavailable ...string) string {
	t.Helper()
	var registry *httptest.Server
	registry = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, isArchive := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".tgz")
		version, ok := packages[name]
		if !ok || (isArchive && slices.Contains(unavailable, name)) {
			http.NotFound(w, r)
			return
		}
		var extra string
		code := fmt.Sprintf("module.exports = %q", version)
		switch name {
		case "libsql", "driver", "@next/safe-image-optimization":
			target := map[string]string{"driver": "@driver/linux-arm64", "libsql": "@libsql/linux-arm64-gnu", "@next/safe-image-optimization": "@next/safe-image-optimization-linux-arm64-gnu"}[name]
			extra = fmt.Sprintf(`,"optionalDependencies":{%q:%q}`, target, version)
			code = fmt.Sprintf("module.exports = require(%q)", target)
		case "wrapper":
			extra = `,"dependencies":{"libsql":"1.2.3"}`
		case "optional-peer":
			extra = `,"optionalDependencies":{"missing-addon":"1","@driver/linux-arm64-musl":"1"}`
		case "@driver/linux-arm64", "@libsql/linux-arm64-gnu", "@next/safe-image-optimization-linux-arm64-gnu":
			extra = `,"os":["linux"],"cpu":["arm64"],"libc":["glibc"]`
			code = `module.exports = "arm64"`
		}
		manifest := fmt.Sprintf(`{"name": %q, "version": %q, "scripts":{"install":"exit 1"},"dist": {"tarball": "%s/%s.tgz"}%s}`, name, version, registry.URL, name, extra)
		if !isArchive {
			fmt.Fprintf(w, `{"name": %q, "dist-tags": {"latest": %q}, "versions": {%q: %s}}`, name, version, version, manifest)
			return
		}
		zipped := gzip.NewWriter(w)
		archive := tar.NewWriter(zipped)
		for path, content := range map[string]string{
			"package/package.json": manifest, "package/index.js": code, "package/lib/binary": "arm64",
			"package/.netrc": "private", "package/lib/.YARNRC.yml": "private", "package/.git/config": "private",
		} {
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
			"an unknown native addon in built JavaScript": {
				files{"index.js": `require("./native.node")`, "native.node": "invalid", "package.json": `{"main":"index.js"}`}, Server(nil), failure.NativeModuleIncompatible, "add the package",
			},
			"a native addon read as an asset by a TypeScript bundle": {
				files{"index.ts": `require("node:fs").readFileSync(require("node:path").join(process.cwd(), "host.node"))`, "host.node": "invalid", "package.json": `{"main":"index.ts"}`}, Server(nil), failure.NativeModuleIncompatible, "add the package",
			},
			"a missing static import": {
				files{"index.ts": `import {render} from "@react-email/components";console.log(render())`, "package.json": `{"main":"index.ts"}`}, Server(nil), failure.BuildFailed, "install missing packages",
			},
			"a workspace package that has not been built": {
				files{"package.json": `{"main":"dist/main.cjs","dependencies":{"@repo/logger":"workspace:*"}}`, "dist/main.cjs": `require("@repo/logger")`, "node_modules/@repo/logger/package.json": `{"main":"dist/index.js"}`}, Server(nil), failure.BuildFailed, "install missing packages",
			},
			"two importers that need different versions of a runtime package": {
				files{
					"package.json":                                        `{"main":"index.js"}`,
					"index.js":                                            `require("bcrypt");require("other")`,
					"node_modules/bcrypt/package.json":                    `{"name":"bcrypt","version":"6.0.0"}`,
					"node_modules/bcrypt/index.js":                        "",
					"node_modules/other/index.js":                         `require("bcrypt")`,
					"node_modules/other/node_modules/bcrypt/package.json": `{"name":"bcrypt","version":"6.1.0"}`,
					"node_modules/other/node_modules/bcrypt/index.js":     "",
				}, Server(nil), failure.NativeModuleIncompatible, "use the same external package version",
			},
			"an invalid external name": {
				files{"package.json": `{"main":"index.ts","ocel":{"external":["../secret"]}}`, "index.ts": ""}, Server(nil), failure.InvalidConfig, "use package names",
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
