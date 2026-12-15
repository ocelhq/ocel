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
	t.Run("an app's variables come from its env files", func(t *testing.T) {
		app := files{".env": "BOTH=shared\nONLY_SHARED=shared", ".env.production": productionFile, ".env.staging": "STAGING=1"}
		got, log := variablesReader(Variables).from(t, writeFiles(t, app))
		want := map[string]string{
			"BOTH": "production", "ONLY_SHARED": "shared", "PLAIN": "pa$word", "QUOTED": "two\nlines",
			"LITERAL": `a "quoted" #value`, "EMPTY": "", "URL": "https://${HOST}/v1", "HOST": "api.example",
		}
		if !maps.Equal(got, want) {
			t.Errorf("got  %q\nwant %q", got, want)
		}
		if want := "variables: BOTH, EMPTY, HOST, LITERAL, ONLY_SHARED, PLAIN, QUOTED, URL\n"; log != want {
			t.Errorf("the log is %q, want %q", log, want)
		}
	})
	t.Run("an app without env files has no variables", func(t *testing.T) {
		got, log := variablesReader(Variables).from(t, writeFiles(t, files{".env.staging": "STAGING=1"}))
		if len(got) != 0 || log != "" {
			t.Errorf("got %q and the log %q", got, log)
		}
	})
	t.Run("local env files stay local", func(t *testing.T) {
		got, log := variablesReader(Variables).from(t, writeFiles(t, files{
			".env":                  "BOTH=shared",
			".env.local":            "BOTH=local\nONLY_LOCAL=secret\nNODE_ENV=development",
			".env.production.local": "ALSO_LOCAL=secret",
		}))
		if want := map[string]string{"BOTH": "shared"}; !maps.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
		if want := "not deployed: ALSO_LOCAL, ONLY_LOCAL are only in .local files"; !strings.Contains(log, want) || strings.Contains(log, "secret") {
			t.Errorf("the log is %q, want %q", log, want)
		}
	})
	t.Run("the build script sees the app's variables", func(t *testing.T) {
		app := files{
			"package.json": `{"scripts": {"build": "node build.js"}}`,
			"build.js":     `require("fs").writeFileSync("index.js", "require('express'); console.log(" + JSON.stringify(process.env.BOTH) + ")")`,
		}
		maps.Copy(app, installedExpress)
		t.Setenv("BOTH", "shell")
		functionDir, function, log, err := buildWith(t, writeFiles(t, app), ServerUsing("express", []string{"index.js"}), map[string]string{"BOTH": "production"})
		if err != nil {
			t.Fatalf("%v\n%s", err, log)
		}
		if got := runHandler(t, functionDir, function); got != "production" {
			t.Errorf("the build saw %q, want production", got)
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
	t.Run("are what Next.js reads", func(t *testing.T) {
		dir := writeFiles(t, files{
			".env":            "BOTH=shared\nONLY_SHARED=$BOTH\nFROM_PRODUCTION=$HOST",
			".env.production": productionFile + `ESCAPED=pa\$word`,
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

		if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("BOTH=local"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, _ := variablesReader(NextjsVariables).from(t, dir)
		if !maps.Equal(got, want) || got["URL"] != "https://api.example/v1" {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	})
}
