package node

import (
	"errors"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/failure"
)

func TestCompile(t *testing.T) {
	t.Run("a dependency cannot embed a private file in the bundle", func(t *testing.T) {
		dir := writeFiles(t, files{
			"index.ts":                                 `require("client")`,
			"node_modules/client/index.js":             `console.log(require("./.env.production.json"))`,
			"node_modules/client/.env.production.json": `{"secret":"private-marker"}`,
		})
		_, err := compile(dir, "index.ts", externals{})
		var failed *failure.Error
		if !errors.As(err, &failed) || failed.Code != failure.BuildFailed || !strings.Contains(failed.Output, ".env.production.json") || strings.Contains(failed.Output, "private-marker") {
			t.Fatalf("expected a private file error without its contents, got %+v", failed)
		}
	})
	t.Run("an import resolving directly to a native binding stays external", func(t *testing.T) {
		dir := writeFiles(t, files{
			"index.ts": `import binding from "@vendor/binding"; console.log(binding)`,
			"node_modules/@vendor/binding/package.json": `{"name":"@vendor/binding","version":"2.0.0","main":"binding.node"}`,
			"node_modules/@vendor/binding/binding.node": "host",
		})
		versions := externals{}
		if _, err := compile(dir, "index.ts", versions); err != nil {
			t.Fatal(err)
		}
		if versions["@vendor/binding"] != "2.0.0" {
			t.Errorf("got %v, want @vendor/binding 2.0.0", versions)
		}
	})
	t.Run("a dependency can guard a macOS-only import on Linux", func(t *testing.T) {
		dir := writeFiles(t, files{
			"index.ts":                      `require("watcher")`,
			"node_modules/watcher/index.js": `if (process.platform === "darwin") require("fsevents")`,
		})
		versions := externals{}
		if _, err := compile(dir, "index.ts", versions); err != nil {
			t.Fatal(err)
		}
		if len(versions) != 0 {
			t.Errorf("unexpected runtime packages: %v", versions)
		}
	})
	t.Run("the version comes from the package esbuild resolved through a path mapping", func(t *testing.T) {
		dir := writeFiles(t, files{
			"index.ts":                                   `import logger from "pino"; console.log(logger)`,
			"tsconfig.json":                              `{"compilerOptions":{"paths":{"pino":["./vendor/node_modules/pino/dist/index.js"]}}}`,
			"node_modules/pino/package.json":             `{"name":"pino","version":"1.0.0"}`,
			"vendor/node_modules/pino/package.json":      `{"name":"pino","version":"2.0.0"}`,
			"vendor/node_modules/pino/dist/package.json": `{"type":"module"}`,
			"vendor/node_modules/pino/dist/index.js":     `export default "host"`,
		})
		versions := externals{}
		if _, err := compile(dir, "index.ts", versions); err != nil {
			t.Fatal(err)
		}
		if versions["pino"] != "2.0.0" {
			t.Errorf("got %v, want pino 2.0.0", versions)
		}
	})
	t.Run("two imports of incompatible external versions fail before installation", func(t *testing.T) {
		dir := writeFiles(t, files{
			"index.ts":                                           `require("pino"); require("client")`,
			"node_modules/pino/package.json":                     `{"name":"pino","version":"1.0.0"}`,
			"node_modules/pino/index.js":                         "",
			"node_modules/client/index.js":                       `require("pino")`,
			"node_modules/client/node_modules/pino/package.json": `{"name":"pino","version":"2.0.0"}`,
			"node_modules/client/node_modules/pino/index.js":     "",
		})
		_, err := compile(dir, "index.ts", externals{})
		var coded *failure.Error
		if !errors.As(err, &coded) || coded.Code != failure.NativeModuleIncompatible {
			t.Fatalf("got %v, want conflicting external versions", err)
		}
	})
}
