package build

import (
	"slices"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/source"
)

func TestFindEntrypoint(t *testing.T) {
	const imports = `import express from "express"`
	for name, tc := range map[string]struct {
		files        files
		configured   string
		file         string
		alternatives []string
		err          string
	}{
		"only the file that imports the library": {files: files{"src/app.ts": imports, "src/server.ts": `import "./app"`}, file: "src/app.ts"},
		"the first of several":                   {files: files{"server.js": imports, "index.js": imports}, file: "index.js", alternatives: []string{"server.js"}},
		"main when no candidate imports it":      {files: files{"package.json": `{"main": "dist/api.js"}`, "dist/api.js": "", "index.js": ""}, file: "dist/api.js"},
		"a main that does not exist":             {files: files{"package.json": `{"main": "dist/api.js"}`}, err: "no entrypoint found"},
		"a main outside the app":                 {files: files{"package.json": `{"main": "../api.js"}`}, err: "no entrypoint found"},
		"candidates that do not import it":       {files: files{"index.js": ""}, err: "no entrypoint imports express (found index.js)"},
		"configured":                             {files: files{"index.js": imports, "start.ts": ""}, configured: "start.ts", file: "start.ts"},
		"configured but missing":                 {files: files{"index.js": imports}, configured: "start.ts", err: `entrypoint "start.ts" in ocel.json`},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := source.Read(writeFiles(t, tc.files))
			if err != nil {
				t.Fatal(err)
			}
			got, err := findEntrypoint(dir, tc.configured, "express", []string{"index.js", "server.js", "src/app.ts", "src/server.ts"})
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
		})
	}
}
