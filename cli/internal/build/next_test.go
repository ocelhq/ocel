package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/source"
)

const fakeNextBuild = `
const fs = require("fs");
if (process.env.NEXT_PRIVATE_STANDALONE) {
  fs.mkdirSync(".next/standalone/apps/web", { recursive: true });
  fs.writeFileSync(".next/standalone/apps/web/server.js", "");
}
fs.mkdirSync(".next/static", { recursive: true });
fs.writeFileSync(".next/static/main.js", "");
fs.writeFileSync(".next/required-server-files.json", JSON.stringify({ relativeAppDir: "apps/web" }));
`

func TestNextBuildPutsStaticFilesBesideTheServer(t *testing.T) {
	dir := writeFiles(t, files{
		"package.json":    `{"scripts": {"build": "node build.cjs"}}`,
		"build.cjs":       fakeNextBuild,
		"public/logo.svg": "",
	})
	outputDir := filepath.Join(dir, ".ocel", "output", "web")
	if err := Run(t.Context(), Next, Input{AppDir: dir, OutputDir: outputDir}); err != nil {
		t.Fatal(err)
	}

	output, err := source.Read(outputDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"apps/web/server.js", "apps/web/.next/static/main.js", "apps/web/public/logo.svg"} {
		if !output.Has(file) {
			t.Errorf("the output has no %s", file)
		}
	}
	entry, err := os.ReadFile(filepath.Join(outputDir, outputEntry))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(entry), `import("./apps/web/server.js")`) {
		t.Errorf("entry = %s", entry)
	}
}

func TestNextBuildRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		files      files
		entrypoint string
		err        string
	}{
		"a stale standalone server": {files{"package.json": `{}`, ".next/standalone/server.js": ""}, "", "wrote no .next/standalone"},
		"an entrypoint":             {files{"package.json": `{}`}, "server.js", "Next.js has no entrypoint"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeFiles(t, tc.files)
			in := Input{AppDir: dir, OutputDir: filepath.Join(dir, "out"), Entrypoint: tc.entrypoint}
			if err := Run(t.Context(), Next, in); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("err = %v, want one containing %q", err, tc.err)
			}
		})
	}
}
