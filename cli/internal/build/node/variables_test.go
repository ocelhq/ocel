package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/progress"
)

const productionFile = `
# comment
BOTH=production
PLAIN=pa$word # comment
export QUOTED="two
lines"
LITERAL='a "quoted" #value'
EMPTY=
URL=https://${HOST}/v1
HOST=api.example
NODE_ENV=development
`

type variablesReader func(ctx context.Context, dir, environment string) (map[string]string, error)

func (read variablesReader) from(t *testing.T, dir string) (variables map[string]string, log string) {
	t.Helper()
	t.Setenv("BOTH", "shell")
	t.Setenv("ONLY_SHELL", "shell")
	var out strings.Builder
	ctx := progress.WithObserver(t.Context(), func(e progress.Event) { fmt.Fprintln(&out, e.Text) })
	variables, err := read(ctx, dir, "production")
	if err != nil {
		t.Fatal(err)
	}
	return variables, out.String()
}

func TestVariables(t *testing.T) {
	t.Run("only the app's production file supplies variables", func(t *testing.T) {
		app := files{".env": "BOTH=shared\nONLY_SHARED=shared", ".env.production": productionFile, ".env.staging": "STAGING=1"}
		got, log := variablesReader(Variables).from(t, writeFiles(t, app))
		want := map[string]string{
			"BOTH": "production", "PLAIN": "pa$word", "QUOTED": "two\nlines",
			"LITERAL": `a "quoted" #value`, "EMPTY": "", "URL": "https://${HOST}/v1", "HOST": "api.example",
		}
		if !maps.Equal(got, want) {
			t.Errorf("got  %q\nwant %q", got, want)
		}
		if want := "variables: BOTH, EMPTY, HOST, LITERAL, PLAIN, QUOTED, URL\n"; log != want {
			t.Errorf("the log is %q, want %q", log, want)
		}
	})
	t.Run("both readers silently ignore other files when the app has no production file", func(t *testing.T) {
		dir := writeFiles(t, files{
			".env":                      "ONLY_SHARED=shared",
			".env.local":                "ONLY_LOCAL=secret",
			".env.production.local":     "ALSO_LOCAL=secret",
			".env.staging":              "STAGING=1",
			".env.example":              "FOO=",
			"workspace/.env.production": "ROOT=secret",
			"workspace/apps/api/.env":   "DATABASE_URL=local",
		})
		for _, read := range []variablesReader{Variables, NextjsVariables} {
			for _, app := range []string{dir, filepath.Join(dir, "workspace/apps/api")} {
				got, log := read.from(t, app)
				if len(got) != 0 || log != "" {
					t.Errorf("got %q and the log %q", got, log)
				}
			}
		}
	})
	t.Run("the build script gets production values and ignores the base file", func(t *testing.T) {
		app := files{
			".env":            "BOTH=local\nLOCAL_ONLY=local",
			".env.production": "BOTH=production",
			"package.json":    `{"scripts": {"build": "node build.js"}}`,
			"build.js": `const value = process.env.BOTH + "/" + process.env.LOCAL_ONLY;
require("fs").writeFileSync("index.js", "require('express'); console.log(" + JSON.stringify(value) + ")")`,
		}
		maps.Copy(app, installedExpress)
		dir := writeFiles(t, app)
		t.Setenv("LOCAL_ONLY", "shell")
		variables, _ := variablesReader(Variables).from(t, dir)
		functionDir, function, log, err := buildWith(t, dir, ServerUsing("express", []string{"index.js"}), variables)
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, functionDir, function); got != "production/shell" {
			t.Errorf("the build saw %q, want production/shell", got)
		}
	})
	t.Run("env files are not in the function", func(t *testing.T) {
		app := files{
			"index.js":        `const path = require("path"); const fs = require("fs"); require("express"); fs.existsSync(path.join(__dirname, ".env")); fs.existsSync(path.join(__dirname, ".env.production"))`,
			".env":            "SECRET=1",
			".env.production": "SECRET=2",
		}
		maps.Copy(app, installedExpress)
		functionDir, _, _, err := buildIn(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{".env", ".env.production"} {
			if _, err := os.Stat(filepath.Join(functionDir, name)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s is in the function", name)
			}
		}
	})
}

func TestNextjsVariables(t *testing.T) {
	t.Run("Next.js expands variables using only the production file", func(t *testing.T) {
		dir := writeFiles(t, files{
			".env.production": productionFile + `FROM_SHELL=$ONLY_SHELL
FROM_LOCAL=$ONLY_LOCAL
ESCAPED=pa\$word`,
		})
		if err := os.Symlink(filepath.Join(installNextjsApp(t, "nextjs"), "node_modules"), filepath.Join(dir, "node_modules")); err != nil {
			t.Fatal(err)
		}
		const nextjsReads = `const { loadEnvConfig } = require(require.resolve("@next/env", { paths: [require.resolve("next")] })); process.stdout.write(JSON.stringify(loadEnvConfig(process.cwd(), false).parsedEnv))`
		reference := exec.Command("node", "--eval", nextjsReads)
		reference.Dir, reference.Env = dir, []string{"PATH=" + os.Getenv("PATH")}
		raw, err := reference.Output()
		if err != nil {
			t.Fatal(err)
		}
		var want map[string]string
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		delete(want, modeVariable)

		for _, name := range []string{".env", ".env.local", ".env.production.local"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("BOTH=local\nONLY_LOCAL=secret"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got, log := variablesReader(NextjsVariables).from(t, dir)
		if strings.Contains(log, "ONLY_LOCAL") {
			t.Errorf("the log mentions a local variable: %q", log)
		}
		if !maps.Equal(got, want) || got["URL"] != "https://api.example/v1" {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	})
}
