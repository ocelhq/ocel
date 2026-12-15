package node

import (
	"slices"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/source"
)

type entrypointCase struct {
	files        files
	file         string
	alternatives []string
	err          string
}

func (tc entrypointCase) check(t *testing.T, find func(source.Dir) (entrypoint, error)) {
	t.Helper()
	dir, err := source.Read(writeFiles(t, tc.files))
	if err != nil {
		t.Fatal(err)
	}
	got, err := find(dir)
	if tc.err != "" {
		if err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Fatalf("err = %v, want one containing %q", err, tc.err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if got.file != tc.file || !slices.Equal(got.alternatives, tc.alternatives) {
		t.Errorf("got %+v, want %s and alternatives %v", got, tc.file, tc.alternatives)
	}
}

func TestFindServerEntrypoint(t *testing.T) {
	const imports = `import express from "express"`
	for name, tc := range map[string]entrypointCase{
		"only the file that imports express":   {files: files{"src/app.ts": imports, "src/server.ts": `import "./app"`}, file: "src/app.ts"},
		"the first of several":                 {files: files{"server.js": imports, "index.js": imports}, file: "index.js", alternatives: []string{"server.js"}},
		"main before the source it came from":  {files: files{"package.json": `{"main": "dist/index.js"}`, "dist/index.js": "", "index.js": imports}, file: "dist/index.js"},
		"a main that does not exist":           {files: files{"package.json": `{"main": "dist/api.js"}`, "index.js": imports}, file: "index.js"},
		"a main outside the app":               {files: files{"package.json": `{"main": "../api.js"}`}, err: "no entrypoint found"},
		"candidates that do not import it":     {files: files{"index.js": ""}, err: "no entrypoint found"},
		"a file called server":                 {files: files{"index.js": "", "server.js": ""}, file: "server.js"},
		"a start script nothing was built for": {files: files{"package.json": `{"scripts": {"start": "node dist/index.js"}}`}, err: "the start script runs dist/index.js, which isn't there"},
		"the file the start script runs":       {files: files{"package.json": `{"scripts": {"start": "NODE_ENV=production node -r ./tracing.js dist/server.js"}}`, "tracing.js": "", "dist/server.js": "", "index.js": imports}, file: "dist/server.js"},
		"a start script without an extension":  {files: files{"package.json": `{"scripts": {"start": "node ./bin/www"}}`, "bin/www": "", "app.js": imports}, file: "bin/www"},
		"a start script that runs typescript":  {files: files{"package.json": `{"scripts": {"start": "tsx watch src/main.ts"}}`, "src/main.ts": ""}, file: "src/main.ts"},
		"a start script that runs main":        {files: files{"package.json": `{"main": "api.js", "scripts": {"start": "node ."}}`, "api.js": ""}, file: "api.js"},
		"a start script with another runner":   {files: files{"package.json": `{"scripts": {"start": "pm2 start ecosystem.config.js"}}`, "ecosystem.config.js": "", "index.js": imports}, file: "index.js"},
		"start:prod before start":              {files: files{"package.json": `{"scripts": {"start": "tsx index.ts", "start:prod": "npm run build && node dist/index.js"}}`, "index.ts": imports, "dist/index.js": ""}, file: "dist/index.js"},
		"a start script whose file is missing": {files: files{"package.json": `{"scripts": {"start": "node dist/index.js"}}`, "src/index.ts": imports}, file: "src/index.ts"},
	} {
		t.Run(name, func(t *testing.T) {
			tc.check(t, func(dir source.Dir) (entrypoint, error) {
				return findServerEntrypoint(dir, []string{"index.js", "server.js", "src/app.ts", "src/index.ts", "src/server.ts"}, "express")
			})
		})
	}
}

func TestFindNestEntrypoint(t *testing.T) {
	for name, tc := range map[string]entrypointCase{
		"what start:prod runs":   {files: files{"package.json": `{"scripts": {"start": "nest start", "start:prod": "node dist/apps/api/main"}}`, "dist/apps/api/main.js": ""}, file: "dist/apps/api/main.js"},
		"the default output":     {files: files{"dist/main.js": ""}, file: "dist/main.js"},
		"output that keeps src":  {files: files{"dist/src/main.js": ""}, file: "dist/src/main.js"},
		"a build that left none": {files: files{"src/main.ts": ""}, err: "the build left no dist/main.js"},
	} {
		t.Run(name, func(t *testing.T) { tc.check(t, findNestEntrypoint) })
	}
}
