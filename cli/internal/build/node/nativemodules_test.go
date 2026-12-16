package node

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/failure"
)

func TestSwapForLinuxArm64(t *testing.T) {
	t.Run("libsql needs its target even when the trace contains no binary", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json": `{"optionalDependencies":{"@libsql/darwin-arm64":"1","@libsql/linux-arm64-gnu":"1","@libsql/linux-arm64-musl":"1"}}`,
			"node_modules/libsql/index.js":     "module.exports = require(`@libsql/${process.platform}-${process.arch}`)",
			"node_modules/next/package.json":   `{"optionalDependencies":{"@next/swc-darwin-arm64":"2","@next/swc-linux-arm64-gnu":"2"}}`,
		}
		root := writeFiles(t, app)
		_, got, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/libsql")}}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %v, %v, want %v", got, err, want)
		}
	})
	t.Run("a linked workspace source loads only its nearest package's binary", func(t *testing.T) {
		app := files{
			"package.json":                `{"name":"root","optionalDependencies":{"@root/linux-arm64-gnu":"1"}}`,
			"packages/greet/package.json": `{"name":"greet","optionalDependencies":{"@greet/linux-arm64-gnu":"2"}}`,
			"packages/greet/index.ts":     "export const greet = require('@greet/' + process.platform + '-' + process.arch)",
		}
		root := writeFiles(t, app)
		link(t, root, "apps/api/node_modules/greet", "../../../packages/greet")
		traced := append(tracedFiles(root, app), filepath.Join(root, "apps/api/node_modules/greet"))
		_, missing, err := swapForLinuxArm64(t.Context(), traced)
		want := []prebuiltPackage{{name: "@greet/linux-arm64-gnu", version: "2", usedFrom: filepath.Join(root, "packages/greet")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
	})
	t.Run("dropping a linked Darwin workspace removes its real files and nested dependencies", func(t *testing.T) {
		app := files{
			"package.json":                                        `{"optionalDependencies":{"mac-helper":"1"}}`,
			"packages/mac-helper/package.json":                    `{"name":"mac-helper","os":["darwin"]}`,
			"packages/mac-helper/addon.node":                      "mac",
			"packages/mac-helper/node_modules/binding/index.node": "mac",
			"packages/other/package.json":                         `{"name":"other"}`,
			"packages/other/index.js":                             "module.exports = {}",
		}
		root := writeFiles(t, app)
		link(t, root, "node_modules/mac-helper", "../packages/mac-helper")
		traced := append(tracedFiles(root, app), filepath.Join(root, "node_modules/mac-helper"))
		kept, missing, err := swapForLinuxArm64(t.Context(), traced)
		want := []string{filepath.Join(root, "package.json"), filepath.Join(root, "packages/other/index.js"), filepath.Join(root, "packages/other/package.json")}
		if err != nil || len(missing) != 0 || !slices.Equal(kept, want) {
			t.Fatalf("kept %v, missing %v, error %v, want kept %v", kept, missing, err, want)
		}
		if err := writeFile(filepath.Join(root, "packages/other/package.json"), []byte(`{"dependencies":{"mac-helper":"1"}}`)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := swapForLinuxArm64(t.Context(), traced); err == nil {
			t.Fatal("a required incompatible workspace was dropped")
		}
	})
	t.Run("a loader stages a linked binary whose real files are under a dropped workspace", func(t *testing.T) {
		app := files{
			"package.json":                     `{"optionalDependencies":{"mac-helper":"1"}}`,
			"packages/mac-helper/package.json": `{"name":"mac-helper","os":["darwin"]}`,
			"packages/mac-helper/node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
			"packages/mac-helper/node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
			"node_modules/libsql/package.json":                                      `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/libsql/index.js":                                          "module.exports = require('@libsql/linux-arm64-gnu')",
		}
		root := writeFiles(t, app)
		link(t, root, "node_modules/mac-helper", "../packages/mac-helper")
		link(t, root, "node_modules/libsql/node_modules/@libsql/linux-arm64-gnu", "../../../../packages/mac-helper/node_modules/@libsql/linux-arm64-gnu")
		traced := append(tracedFiles(root, app), filepath.Join(root, "node_modules/libsql/node_modules/@libsql/linux-arm64-gnu"))
		kept, missing, err := swapForLinuxArm64(t.Context(), traced)
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/libsql"), installed: filepath.Join(root, "packages/mac-helper/node_modules/@libsql/linux-arm64-gnu")}}
		if err != nil || len(kept) != 3 || !slices.Equal(missing, want) {
			t.Fatalf("kept %v, missing %v, error %v, want missing %v", kept, missing, err, want)
		}
	})
	t.Run("a traced target worker is reused and the host worker is removed", func(t *testing.T) {
		app := files{
			"node_modules/@next/safe-image-optimization/package.json":              `{"optionalDependencies":{"@next/safe-image-optimization-win32-x64-msvc":"1","@next/safe-image-optimization-linux-arm64-gnu":"1"}}`,
			"node_modules/@next/safe-image-optimization-win32-x64-msvc/worker.exe": "windows",
			"node_modules/@next/safe-image-optimization-linux-arm64-gnu/worker":    linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		manifest := filepath.Join(root, "node_modules/@next/safe-image-optimization-linux-arm64-gnu/package.json")
		if err := writeFile(manifest, []byte(`{"name":"@next/safe-image-optimization-linux-arm64-gnu","version":"1"}`)); err != nil {
			t.Fatal(err)
		}
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		if err != nil || len(missing) != 0 || len(kept) != 2 || !slices.Contains(kept, filepath.Join(root, "node_modules/@next/safe-image-optimization-linux-arm64-gnu/worker")) {
			t.Fatalf("kept %v, missing %v, error %v", kept, missing, err)
		}
	})
	t.Run("a linked package with a traced loader still needs its missing binary once", func(t *testing.T) {
		app := files{
			"node_modules/.pnpm/libsql/node_modules/libsql/package.json":              `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/.pnpm/libsql/node_modules/libsql/index.js":                  "module.exports = require('@libsql/linux-arm64-gnu')",
			"node_modules/.pnpm/libsql/node_modules/@libsql/linux-arm64-gnu/index.js": "module.exports = require('./native.node')",
		}
		root := writeFiles(t, app)
		link := filepath.Join(root, "node_modules/libsql")
		if err := os.Symlink(filepath.FromSlash(".pnpm/libsql/node_modules/libsql"), link); err != nil {
			t.Skip(err)
		}
		_, got, err := swapForLinuxArm64(t.Context(), append(tracedFiles(root, app), link))
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/.pnpm/libsql/node_modules/libsql")}}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %v, %v, want %v", got, err, want)
		}
	})
	t.Run("a Darwin package is dropped unless a kept package requires it", func(t *testing.T) {
		app := files{
			"node_modules/chokidar/package.json":  `{"optionalDependencies":{"fsevents":"2"}}`,
			"node_modules/fsevents/package.json":  `{"os":["darwin"]}`,
			"node_modules/fsevents/fsevents.node": "mac",
		}
		root := writeFiles(t, app)
		files := tracedFiles(root, app)
		kept, missing, err := swapForLinuxArm64(t.Context(), files)
		if err != nil || len(kept) != 1 || len(missing) != 0 {
			t.Fatalf("kept %v, missing %v, error %v", kept, missing, err)
		}
		if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"dependencies":{"fsevents":"2"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := swapForLinuxArm64(t.Context(), append(files, filepath.Join(root, "package.json"))); err == nil {
			t.Fatal("a required incompatible addon was accepted")
		}
	})
	t.Run("a host variant the app declares is still replaced by its Linux arm64 sibling", func(t *testing.T) {
		app := files{
			"package.json":                                     `{"dependencies":{"sharp":"1","@img/sharp-linux-x64":"1"}}`,
			"node_modules/sharp/package.json":                  `{"name":"sharp","optionalDependencies":{"@img/sharp-linux-x64":"1","@img/sharp-linux-arm64":"1"}}`,
			"node_modules/@img/sharp-linux-x64/package.json":   `{"os":["linux"]}`,
			"node_modules/@img/sharp-linux-x64/lib/sharp.node": "x64",
		}
		root := writeFiles(t, app)
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "@img/sharp-linux-arm64", version: "1", usedFrom: filepath.Join(root, "node_modules/sharp")}}
		if err != nil || !slices.Equal(missing, want) || len(kept) != 2 {
			t.Fatalf("kept %v, missing %v, error %v, want missing %v", kept, missing, err, want)
		}
	})
	t.Run("a linked host variant is dropped when the app path runs through a symlink", func(t *testing.T) {
		app := files{
			"node_modules/.pnpm/libsql/node_modules/libsql/package.json":                      `{"optionalDependencies":{"@libsql/darwin-arm64":"1","@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/.pnpm/libsql-darwin/node_modules/@libsql/darwin-arm64/package.json": `{"os":["darwin"]}`,
			"node_modules/.pnpm/libsql-darwin/node_modules/@libsql/darwin-arm64/index.node":   "mac",
		}
		real := writeFiles(t, app)
		root := filepath.Join(t.TempDir(), "app")
		if err := os.Symlink(real, root); err != nil {
			t.Skip(err)
		}
		link := filepath.Join(root, "node_modules/.pnpm/libsql/node_modules/@libsql/darwin-arm64")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.FromSlash("../../../libsql-darwin/node_modules/@libsql/darwin-arm64"), link); err != nil {
			t.Skip(err)
		}
		kept, missing, err := swapForLinuxArm64(t.Context(), append(tracedFiles(root, app), link))
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/.pnpm/libsql/node_modules/libsql")}}
		if err != nil || !slices.Equal(missing, want) || len(kept) != 1 {
			t.Fatalf("kept %v, missing %v, error %v, want missing %v", kept, missing, err, want)
		}
	})
	t.Run("a dependency of a dropped package is not required by it", func(t *testing.T) {
		app := files{
			"node_modules/app-builder/package.json":          `{"optionalDependencies":{"dmg-license":"1"}}`,
			"node_modules/dmg-license/package.json":          `{"os":["darwin"],"dependencies":{"iconv-corefoundation":"1"}}`,
			"node_modules/iconv-corefoundation/package.json": `{"os":["darwin"]}`,
			"node_modules/iconv-corefoundation/lib.node":     "mac",
		}
		root := writeFiles(t, app)
		kept, _, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		if err != nil || len(kept) != 1 {
			t.Fatalf("kept %v, error %v", kept, err)
		}
	})
	t.Run("packages nested inside a dropped package are dropped with it", func(t *testing.T) {
		app := files{
			"node_modules/chokidar/package.json":                       `{"optionalDependencies":{"fsevents":"2"}}`,
			"node_modules/fsevents/package.json":                       `{"os":["darwin"],"dependencies":{"bindings":"1"}}`,
			"node_modules/fsevents/node_modules/bindings/package.json": `{}`,
			"node_modules/fsevents/node_modules/bindings/index.js":     "module.exports = {}",
		}
		root := writeFiles(t, app)
		kept, _, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		if err != nil || !slices.Equal(kept, []string{filepath.Join(root, "node_modules/chokidar/package.json")}) {
			t.Fatalf("kept %v, error %v", kept, err)
		}
	})
	t.Run("a package installed under an alias still needs its own Linux arm64 binary", func(t *testing.T) {
		app := files{
			"node_modules/sql/package.json": `{"name":"libsql","optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/sql/index.js":     "module.exports = require('@libsql/linux-arm64-gnu')",
		}
		root := writeFiles(t, app)
		_, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/sql")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
	})
	t.Run("a traced executable script is not taken for the Linux arm64 binary", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/libsql/index.js":                      "module.exports = require('@libsql/linux-arm64-gnu')",
			"node_modules/@libsql/linux-arm64-gnu/index.js":     "module.exports = require('./native.node')",
			"node_modules/@libsql/linux-arm64-gnu/loader.so.js": "module.exports = {}",
		}
		root := writeFiles(t, app)
		if err := os.Chmod(filepath.Join(root, "node_modules/@libsql/linux-arm64-gnu/index.js"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/libsql")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
	})
	t.Run("a package traced only by its manifest needs none of its family", func(t *testing.T) {
		app := files{
			"node_modules/esbuild/package.json": `{"name":"esbuild","optionalDependencies":{"@esbuild/darwin-arm64":"1","@esbuild/linux-arm64":"1"}}`,
		}
		root := writeFiles(t, app)
		_, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		if err != nil || len(missing) != 0 {
			t.Fatalf("missing %v, error %v", missing, err)
		}
	})
	t.Run("a host variant whose pnpm link is not traced is still replaced", func(t *testing.T) {
		app := files{
			"node_modules/.pnpm/sharp/node_modules/sharp/package.json":                                `{"name":"sharp","optionalDependencies":{"@img/sharp-darwin-arm64":"1","@img/sharp-linux-arm64":"1"}}`,
			"node_modules/.pnpm/sharp/node_modules/sharp/index.js":                                    "module.exports = require('@img/sharp-darwin-arm64')",
			"node_modules/.pnpm/img-sharp-darwin/node_modules/@img/sharp-darwin-arm64/lib/sharp.node": "mac",
		}
		root := writeFiles(t, app)
		link(t, root, "node_modules/.pnpm/sharp/node_modules/@img/sharp-darwin-arm64", "../../../img-sharp-darwin/node_modules/@img/sharp-darwin-arm64")
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "@img/sharp-linux-arm64", version: "1", usedFrom: filepath.Join(root, "node_modules/.pnpm/sharp/node_modules/sharp")}}
		if err != nil || !slices.Equal(missing, want) || len(kept) != 2 {
			t.Fatalf("kept %v, missing %v, error %v, want missing %v", kept, missing, err, want)
		}
	})
	t.Run("a link traced with its own files shares the package at its real path", func(t *testing.T) {
		app := files{
			"node_modules/.pnpm/libsql/node_modules/libsql/package.json": `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/.pnpm/libsql/node_modules/libsql/index.js":     "module.exports = require('@libsql/linux-arm64-gnu')",
		}
		root := writeFiles(t, app)
		link := filepath.Join(root, "node_modules/libsql")
		if err := os.Symlink(filepath.FromSlash(".pnpm/libsql/node_modules/libsql"), link); err != nil {
			t.Skip(err)
		}
		traced := []string{link, filepath.Join(link, "package.json"), filepath.Join(root, "node_modules/.pnpm/libsql/node_modules/libsql/index.js")}
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/.pnpm/libsql/node_modules/libsql")}}
		for range 20 {
			if _, missing, err := swapForLinuxArm64(t.Context(), traced); err != nil || !slices.Equal(missing, want) {
				t.Fatalf("got %v, %v, want %v", missing, err, want)
			}
		}
	})
	t.Run("a host variant is kept when npm can't fetch its Linux arm64 sibling", func(t *testing.T) {
		for _, manifest := range []string{`{}`, `{"os":["darwin"]}`} {
			app := files{
				"node_modules/legacy/package.json":                    `{"optionalDependencies":{"legacy~addon-darwin-arm64":"1","legacy~addon-linux-arm64-gnu":"1"}}`,
				"node_modules/legacy/index.js":                        "module.exports = require('legacy~addon-darwin-arm64')",
				"node_modules/legacy~addon-darwin-arm64/package.json": manifest,
				"node_modules/legacy~addon-darwin-arm64/addon.node":   "mac",
			}
			root := writeFiles(t, app)
			_, _, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
			var coded *failure.Error
			if !errors.As(err, &coded) || coded.Code != failure.NativeModuleIncompatible || !strings.Contains(coded.Message, "legacy~addon-darwin-arm64") {
				t.Errorf("manifest %s: got %v, want an incompatible host addon error", manifest, err)
			}
		}
	})
	t.Run("another version's host variant is kept for the package that loads it", func(t *testing.T) {
		x2 := files{
			"node_modules/.pnpm/x@2/node_modules/x/package.json":                      `{"name":"x","optionalDependencies":{"@x/darwin-arm64":"2","@x/linux-arm64-gnu":"2"}}`,
			"node_modules/.pnpm/x@2/node_modules/x/index.js":                          "module.exports = require('@x/darwin-arm64')",
			"node_modules/.pnpm/x-darwin@2/node_modules/@x/darwin-arm64/package.json": `{}`,
			"node_modules/.pnpm/x-darwin@2/node_modules/@x/darwin-arm64/addon.node":   "mac",
		}
		x1 := files{
			"node_modules/.pnpm/x@1/node_modules/x/package.json":               `{"name":"x","optionalDependencies":{"@x/darwin-arm64":"1"}}`,
			"node_modules/.pnpm/x@1/node_modules/x/index.js":                   "module.exports = require('@x/darwin-arm64')",
			"node_modules/.pnpm/x@1/node_modules/@x/darwin-arm64/package.json": `{}`,
			"node_modules/.pnpm/x@1/node_modules/@x/darwin-arm64/addon.node":   "mac",
		}
		root := writeFiles(t, x2)
		link(t, root, "node_modules/.pnpm/x@2/node_modules/@x/darwin-arm64", "../../../x-darwin@2/node_modules/@x/darwin-arm64")
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, x2))
		want := []prebuiltPackage{{name: "@x/linux-arm64-gnu", version: "2", usedFrom: filepath.Join(root, "node_modules/.pnpm/x@2/node_modules/x")}}
		if err != nil || !slices.Equal(missing, want) || len(kept) != 2 {
			t.Fatalf("x@2 alone: kept %v, missing %v, error %v, want missing %v", kept, missing, err, want)
		}
		for name, content := range x1 {
			if err := writeFile(filepath.Join(root, name), []byte(content)); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := swapForLinuxArm64(t.Context(), append(tracedFiles(root, x2), tracedFiles(root, x1)...)); err == nil {
			t.Fatal("dropped the binary x@1 loads without a replacement")
		}
	})
	t.Run("a Darwin package the app requires through an untraced pnpm link is kept", func(t *testing.T) {
		app := files{
			"package.json": `{"dependencies":{"fsevents":"2"}}`,
			"node_modules/.pnpm/chokidar/node_modules/chokidar/package.json":  `{"optionalDependencies":{"fsevents":"2"}}`,
			"node_modules/.pnpm/fsevents/node_modules/fsevents/package.json":  `{"os":["darwin"]}`,
			"node_modules/.pnpm/fsevents/node_modules/fsevents/fsevents.node": "mac",
		}
		root := writeFiles(t, app)
		link(t, root, "node_modules/fsevents", ".pnpm/fsevents/node_modules/fsevents")
		link(t, root, "node_modules/.pnpm/chokidar/node_modules/fsevents", "../../fsevents/node_modules/fsevents")
		if _, _, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app)); err == nil {
			t.Fatal("a required incompatible addon was accepted")
		}
	})
	t.Run("a Darwin package no traced manifest declares is kept", func(t *testing.T) {
		app := files{
			"node_modules/fsevents/package.json":  `{"os":["darwin"]}`,
			"node_modules/fsevents/fsevents.node": "mac",
		}
		root := writeFiles(t, app)
		if _, _, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app)); err == nil {
			t.Fatal("an addon the app may require was dropped")
		}
	})
	t.Run("a linked workspace binary is copied without its private files", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":        `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/libsql/index.js":            "module.exports = require(`@libsql/${process.platform}-${process.arch}`)",
			"packages/binary/package.json":            `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
			"packages/binary/index.node":              linuxArm64Binary(t),
			"packages/binary/.env":                    "private",
			"packages/binary/nested/.env.production":  "private",
			"packages/binary/.npmrc":                  "//registry.npmjs.org/:_authToken=secret",
			"packages/binary/.git/config":             "[remote]",
			"packages/binary/node_modules/x/index.js": "",
		}
		root := writeFiles(t, app)
		link(t, root, "node_modules/@libsql/linux-arm64-gnu", "../../packages/binary")
		link(t, root, "packages/binary/data.txt", "nested/.env.production")
		traced := []string{filepath.Join(root, "node_modules/libsql/package.json"), filepath.Join(root, "node_modules/libsql/index.js")}
		_, missing, err := swapForLinuxArm64(t.Context(), traced)
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/libsql"), installed: filepath.Join(root, "packages/binary")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
		functionDir := t.TempDir()
		if err := installPrebuilt(t.Context(), root, root, functionDir, missing); err != nil {
			t.Fatal(err)
		}
		copied := filepath.Join(functionDir, "node_modules/libsql/node_modules/@libsql/linux-arm64-gnu")
		if _, err := os.Stat(filepath.Join(copied, "index.node")); err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{".env", "nested/.env.production", "data.txt", ".npmrc", ".git", "node_modules"} {
			if _, err := os.Lstat(filepath.Join(copied, private)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s was copied", private)
			}
		}
	})
	t.Run("a workspace range reuses the linked binary whether or not it was traced", func(t *testing.T) {
		for _, spec := range []string{"workspace:*", "workspace:^", "workspace:~", "workspace:^1.2.0"} {
			app := files{
				"node_modules/libsql/package.json": `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"` + spec + `"}}`,
				"node_modules/libsql/index.js":     "module.exports = require('@libsql/linux-arm64-gnu')",
				"packages/binary/package.json":     `{"name":"@libsql/linux-arm64-gnu","version":"1.2.3"}`,
				"packages/binary/index.node":       linuxArm64Binary(t),
			}
			root := writeFiles(t, app)
			link(t, root, "node_modules/@libsql/linux-arm64-gnu", "../../packages/binary")
			trace := append(tracedFiles(root, app), filepath.Join(root, "node_modules/@libsql/linux-arm64-gnu"))
			kept, missing, err := swapForLinuxArm64(t.Context(), trace)
			if err != nil || !slices.Equal(kept, trace) || len(missing) != 0 {
				t.Errorf("%s: kept %v, missing %v, error %v", spec, kept, missing, err)
			}
			loader := filepath.Join(root, "node_modules/libsql")
			_, missing, err = swapForLinuxArm64(t.Context(), []string{filepath.Join(loader, "index.js"), filepath.Join(loader, "package.json")})
			want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: spec, usedFrom: loader, installed: filepath.Join(root, "packages/binary")}}
			if err != nil || !slices.Equal(missing, want) {
				t.Errorf("%s: got %v, %v, want %v", spec, missing, err, want)
			}
		}
	})
	t.Run("a missing or incompatible workspace binary fails before npm pack", func(t *testing.T) {
		for _, tc := range []struct{ spec, manifest string }{
			{"workspace:*", ""},
			{"workspace:^", `{"name":"impostor","version":"1.2.3"}`},
			{"workspace:~", `{"name":"@libsql/linux-arm64-gnu","version":"invalid"}`},
			{"workspace:^2", `{"name":"@libsql/linux-arm64-gnu","version":"1.2.3"}`},
		} {
			app := files{
				"node_modules/libsql/package.json": `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"` + tc.spec + `"}}`,
				"node_modules/libsql/index.js":     "module.exports = require('@libsql/linux-arm64-gnu')",
			}
			if tc.manifest != "" {
				app["node_modules/@libsql/linux-arm64-gnu/package.json"] = tc.manifest
				app["node_modules/@libsql/linux-arm64-gnu/index.node"] = linuxArm64Binary(t)
			}
			root := writeFiles(t, app)
			_, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
			var coded *failure.Error
			if !errors.As(err, &coded) || coded.Code != failure.NativeModuleIncompatible || len(missing) != 0 {
				t.Errorf("%s: got %v, %v, want an incompatible workspace error", tc.spec, missing, err)
			}
		}
	})
	t.Run("a compatible range reuses the selected version whether or not the binary was traced", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"^1.2.0"}}`,
			"node_modules/libsql/index.js":                      "module.exports = require('@libsql/linux-arm64-gnu')",
			"node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1.2.3"}`,
			"node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		trace := tracedFiles(root, app)
		kept, missing, err := swapForLinuxArm64(t.Context(), trace)
		if err != nil || !slices.Equal(kept, trace) || len(missing) != 0 {
			t.Errorf("kept %v, missing %v, error %v", kept, missing, err)
		}
		loader := filepath.Join(root, "node_modules/libsql")
		_, missing, err = swapForLinuxArm64(t.Context(), []string{filepath.Join(loader, "index.js"), filepath.Join(loader, "package.json")})
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "^1.2.0", usedFrom: loader, installed: filepath.Join(root, "node_modules/@libsql/linux-arm64-gnu")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
	})
	t.Run("a version outside the requested range still needs a download", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"~1.2.0"}}`,
			"node_modules/libsql/index.js":                      "module.exports = require('@libsql/linux-arm64-gnu')",
			"node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1.3.0"}`,
			"node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		_, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "~1.2.0", usedFrom: filepath.Join(root, "node_modules/libsql")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
	})
	t.Run("an installed Linux arm64 package of another version is downloaded", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"2"}}`,
			"node_modules/libsql/index.js":                      "module.exports = require(`@libsql/${process.platform}-${process.arch}`)",
			"node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
			"node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		traced := []string{filepath.Join(root, "node_modules/libsql/package.json"), filepath.Join(root, "node_modules/libsql/index.js")}
		_, missing, err := swapForLinuxArm64(t.Context(), traced)
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "2", usedFrom: filepath.Join(root, "node_modules/libsql")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
	})
	t.Run("a traced hoisted binary only satisfies the loader that requested its version", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"2"}}`,
			"node_modules/libsql/index.js":                      "module.exports = require('@libsql/linux-arm64-gnu')",
			"node_modules/old/package.json":                     `{"name":"libsql","optionalDependencies":{"@libsql/linux-arm64-gnu":"=1"}}`,
			"node_modules/old/index.js":                         "module.exports = require('@libsql/linux-arm64-gnu')",
			"node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
			"node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "2", usedFrom: filepath.Join(root, "node_modules/libsql")}}
		if err != nil || !slices.Equal(missing, want) || !slices.Contains(kept, filepath.Join(root, "node_modules/@libsql/linux-arm64-gnu/index.node")) {
			t.Fatalf("kept %v, missing %v, error %v, want missing %v", kept, missing, err, want)
		}
	})
	t.Run("a binary traced for another consumer is copied beside a loader whose pnpm link is not traced", func(t *testing.T) {
		app := files{
			"node_modules/.pnpm/libsql/node_modules/libsql/package.json":                        `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/.pnpm/libsql/node_modules/libsql/index.js":                            "module.exports = require(`@libsql/${process.platform}-${process.arch}`)",
			"node_modules/.pnpm/libsql-arm64/node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
			"node_modules/.pnpm/libsql-arm64/node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		link(t, root, "node_modules/.pnpm/libsql/node_modules/@libsql/linux-arm64-gnu", "../../../libsql-arm64/node_modules/@libsql/linux-arm64-gnu")
		_, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "1", usedFrom: filepath.Join(root, "node_modules/.pnpm/libsql/node_modules/libsql"), installed: filepath.Join(root, "node_modules/.pnpm/libsql-arm64/node_modules/@libsql/linux-arm64-gnu")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
	})
	t.Run("the nearest installed version wins over a traced hoisted one", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                                      `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"2"}}`,
			"node_modules/libsql/index.js":                                          "module.exports = require(`@libsql/${process.platform}-${process.arch}`)",
			"node_modules/@libsql/linux-arm64-gnu/package.json":                     `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
			"node_modules/@libsql/linux-arm64-gnu/index.node":                       linuxArm64Binary(t),
			"node_modules/libsql/node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"2"}`,
			"node_modules/libsql/node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		var traced []string
		for _, file := range tracedFiles(root, app) {
			if !strings.Contains(file, filepath.FromSlash("libsql/node_modules")) {
				traced = append(traced, file)
			}
		}
		_, missing, err := swapForLinuxArm64(t.Context(), traced)
		want := []prebuiltPackage{{name: "@libsql/linux-arm64-gnu", version: "2", usedFrom: filepath.Join(root, "node_modules/libsql"), installed: filepath.Join(root, "node_modules/libsql/node_modules/@libsql/linux-arm64-gnu")}}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("got %v, %v, want %v", missing, err, want)
		}
	})
	t.Run("a hoisted dependency only a dropped package declares is dropped with it", func(t *testing.T) {
		app := files{
			"node_modules/chokidar/package.json":   `{"optionalDependencies":{"fsevents":"2"},"dependencies":{"shared":"1"}}`,
			"node_modules/fsevents/package.json":   `{"os":["darwin"],"dependencies":{"mac-helper":"1","shared":"1"}}`,
			"node_modules/mac-helper/package.json": `{}`,
			"node_modules/mac-helper/helper.node":  "mac",
			"node_modules/shared/package.json":     `{}`,
			"node_modules/shared/index.js":         "module.exports = {}",
		}
		root := writeFiles(t, app)
		kept, _, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []string{filepath.Join(root, "node_modules/chokidar/package.json"), filepath.Join(root, "node_modules/shared/index.js"), filepath.Join(root, "node_modules/shared/package.json")}
		if err != nil || !slices.Equal(kept, want) {
			t.Fatalf("kept %v, error %v, want %v", kept, err, want)
		}
	})
	t.Run("a Darwin addon a kept package needs as a peer is kept", func(t *testing.T) {
		app := files{
			"node_modules/chokidar/package.json":  `{"optionalDependencies":{"fsevents":"2"}}`,
			"node_modules/watcher/package.json":   `{"peerDependencies":{"fsevents":"2"}}`,
			"node_modules/watcher/index.js":       "module.exports = require('fsevents')",
			"node_modules/fsevents/package.json":  `{"os":["darwin"]}`,
			"node_modules/fsevents/fsevents.node": "mac",
		}
		root := writeFiles(t, app)
		if _, _, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app)); err == nil {
			t.Fatal("a required incompatible peer was accepted")
		}
		app["node_modules/watcher/package.json"] = `{"peerDependencies":{"fsevents":"2"},"peerDependenciesMeta":{"fsevents":{"optional":true}}}`
		root = writeFiles(t, app)
		if _, _, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app)); err != nil {
			t.Fatalf("an optional peer was required: %v", err)
		}
	})
	t.Run("a dropped package doesn't replace a host variant the app uses", func(t *testing.T) {
		app := files{
			"package.json":                             `{"dependencies":{"tool-linux-x64":"1"},"optionalDependencies":{"mac-tool":"1"}}`,
			"node_modules/mac-tool/package.json":       `{"os":["darwin"],"optionalDependencies":{"tool-linux-x64":"1","tool-linux-arm64":"1"}}`,
			"node_modules/tool-linux-x64/package.json": `{}`,
			"node_modules/tool-linux-x64/index.js":     "module.exports = {}",
		}
		root := writeFiles(t, app)
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		if err != nil || len(missing) != 0 || !slices.Contains(kept, filepath.Join(root, "node_modules/tool-linux-x64/index.js")) {
			t.Fatalf("kept %v, missing %v, error %v", kept, missing, err)
		}
	})
	t.Run("a portable host variant another kept package needs is kept beside its replacement", func(t *testing.T) {
		app := files{
			"package.json":                             `{"dependencies":{"tool":"1","tool-linux-x64":"1"}}`,
			"node_modules/tool/package.json":           `{"name":"tool","optionalDependencies":{"tool-linux-x64":"1","tool-linux-arm64":"1"}}`,
			"node_modules/tool/index.js":               "module.exports = require(`tool-${process.platform}-${process.arch}`)",
			"node_modules/tool-linux-x64/package.json": `{}`,
			"node_modules/tool-linux-x64/index.js":     "module.exports = {}",
		}
		root := writeFiles(t, app)
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		want := []prebuiltPackage{{name: "tool-linux-arm64", version: "1", usedFrom: filepath.Join(root, "node_modules/tool")}}
		if err != nil || !slices.Equal(missing, want) || !slices.Contains(kept, filepath.Join(root, "node_modules/tool-linux-x64/index.js")) {
			t.Fatalf("kept %v, missing %v, error %v, want missing %v", kept, missing, err, want)
		}
	})
	t.Run("traced files where the prebuilt is installed are left out", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/libsql/index.js":                                      "module.exports = require('@libsql/linux-arm64-gnu')",
			"node_modules/libsql/node_modules/@libsql/linux-arm64-gnu/index.js": "module.exports = require('./native.node')",
		}
		root := writeFiles(t, app)
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		if err != nil || len(missing) != 1 || slices.Contains(kept, filepath.Join(root, "node_modules/libsql/node_modules/@libsql/linux-arm64-gnu/index.js")) {
			t.Fatalf("kept %v, missing %v, error %v", kept, missing, err)
		}
	})
	t.Run("staging a prebuilt keeps its traced nested dependencies", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                                                      `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/libsql/index.js":                                                          "module.exports = require('@libsql/linux-arm64-gnu')",
			"node_modules/libsql/node_modules/@libsql/linux-arm64-gnu/index.js":                     "require('helper')",
			"node_modules/libsql/node_modules/@libsql/linux-arm64-gnu/node_modules/helper/index.js": "module.exports = {}",
		}
		root := writeFiles(t, app)
		kept, missing, err := swapForLinuxArm64(t.Context(), tracedFiles(root, app))
		helper := filepath.Join(root, "node_modules/libsql/node_modules/@libsql/linux-arm64-gnu/node_modules/helper/index.js")
		if err != nil || len(missing) != 1 || !slices.Contains(kept, helper) {
			t.Fatalf("kept %v, missing %v, error %v", kept, missing, err)
		}
	})
	t.Run("an installed package's internal link is copied as the file it points to", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/libsql/index.js":                      "module.exports = require(`@libsql/${process.platform}-${process.arch}`)",
			"node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
			"node_modules/@libsql/linux-arm64-gnu/bin/worker":   linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		link(t, root, "node_modules/@libsql/linux-arm64-gnu/worker", "bin/worker")
		traced := []string{filepath.Join(root, "node_modules/libsql/package.json"), filepath.Join(root, "node_modules/libsql/index.js")}
		_, missing, err := swapForLinuxArm64(t.Context(), traced)
		if err != nil || len(missing) != 1 || missing[0].installed == "" {
			t.Fatalf("missing %v, error %v", missing, err)
		}
		functionDir := t.TempDir()
		if err := installPrebuilt(t.Context(), root, root, functionDir, missing); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(filepath.Join(functionDir, "node_modules/libsql/node_modules/@libsql/linux-arm64-gnu/worker"))
		if err != nil || !info.Mode().IsRegular() {
			t.Fatalf("worker: %v, %v", info, err)
		}
	})
	t.Run("links cannot expose private files under public names", func(t *testing.T) {
		for _, target := range []string{".npmrc", "nested/.git/config"} {
			app := files{
				"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
				"node_modules/libsql/index.js":                      "module.exports = require('@libsql/linux-arm64-gnu')",
				"node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
				"node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
				"node_modules/@libsql/linux-arm64-gnu/" + target:    "private",
			}
			root := writeFiles(t, app)
			link(t, root, "node_modules/@libsql/linux-arm64-gnu/data.txt", target)
			traced := []string{filepath.Join(root, "node_modules/libsql/package.json"), filepath.Join(root, "node_modules/libsql/index.js")}
			_, missing, err := swapForLinuxArm64(t.Context(), traced)
			if err != nil || len(missing) != 1 || missing[0].installed != "" {
				t.Errorf("link to %s: missing %v, error %v", target, missing, err)
			}
		}
	})
	t.Run("an installed package linking outside itself is downloaded instead", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/libsql/index.js":                      "module.exports = require(`@libsql/${process.platform}-${process.arch}`)",
			"node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"@libsql/linux-arm64-gnu","version":"1"}`,
			"node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
			"secret.txt": "secret",
		}
		root := writeFiles(t, app)
		link(t, root, "node_modules/@libsql/linux-arm64-gnu/data.txt", "../../../secret.txt")
		traced := []string{filepath.Join(root, "node_modules/libsql/package.json"), filepath.Join(root, "node_modules/libsql/index.js")}
		_, missing, err := swapForLinuxArm64(t.Context(), traced)
		if err != nil || len(missing) != 1 || missing[0].installed != "" {
			t.Fatalf("missing %v, error %v", missing, err)
		}
	})
	t.Run("an installed package with another name is downloaded instead", func(t *testing.T) {
		app := files{
			"node_modules/libsql/package.json":                  `{"optionalDependencies":{"@libsql/linux-arm64-gnu":"1"}}`,
			"node_modules/libsql/index.js":                      "module.exports = require(`@libsql/${process.platform}-${process.arch}`)",
			"node_modules/@libsql/linux-arm64-gnu/package.json": `{"name":"impostor","version":"1"}`,
			"node_modules/@libsql/linux-arm64-gnu/index.node":   linuxArm64Binary(t),
		}
		root := writeFiles(t, app)
		traced := []string{filepath.Join(root, "node_modules/libsql/package.json"), filepath.Join(root, "node_modules/libsql/index.js")}
		_, missing, err := swapForLinuxArm64(t.Context(), traced)
		if err != nil || len(missing) != 1 || missing[0].installed != "" {
			t.Fatalf("missing %v, error %v", missing, err)
		}
	})
}

func link(t *testing.T, root, from, to string) {
	t.Helper()
	at := filepath.Join(root, filepath.FromSlash(from))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.FromSlash(to), at); err != nil {
		t.Skip(err)
	}
}

func linuxArm64Binary(t *testing.T) string {
	var header bytes.Buffer
	ident := [elf.EI_NIDENT]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)}
	if err := binary.Write(&header, binary.LittleEndian, elf.Header64{
		Ident:   ident,
		Type:    uint16(elf.ET_EXEC),
		Machine: uint16(elf.EM_AARCH64),
		Version: uint32(elf.EV_CURRENT),
		Ehsize:  64,
	}); err != nil {
		t.Fatal(err)
	}
	return header.String()
}

func tracedFiles(root string, app files) []string {
	var paths []string
	for name := range app {
		paths = append(paths, filepath.Join(root, name))
	}
	slices.Sort(paths)
	return paths
}
