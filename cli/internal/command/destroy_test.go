package command

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func runAsAPerson(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"AI_AGENT", "AGENT", "CLAUDECODE", "CODEX_CI", "CODEX_SANDBOX", "CODEX_THREAD_ID", "GEMINI_CLI",
		"CURSOR_AGENT", "COPILOT_CLI", "COPILOT_AGENT", "OPENCODE", "CLINE_ACTIVE",
	} {
		t.Setenv(name, "")
	}
}

func deployAPI(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, home)
	}
	runAsAPerson(t)
	useOnlyTheFakeProvider(t)
	enterExpressApp(t)
	if _, stderr, exitCode := runOcel(t, "deploy", "-p", "fake"); exitCode != 0 {
		t.Fatalf("exit %d\n%s", exitCode, stderr)
	}
}

func TestDestroy(t *testing.T) {
	t.Run("a person can destroy a named project from a read-only directory after confirmation", func(t *testing.T) {
		deployAPI(t)

		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		_, stderr, exitCode := runOcel(t, "destroy", "api", "-p", "fake")
		for _, want := range []string{"Deployed from local/", "https://api-production-api.example", "(confirmation_required)"} {
			if exitCode != 1 || !strings.Contains(stderr, want) {
				t.Fatalf("exit %d, want %q in\n%s", exitCode, want, stderr)
			}
		}
		_, stderr, exitCode = runOcel(t, "destroy", "api", "-p", "fake", "--yes")
		if exitCode != 0 || !strings.Contains(stderr, `✓ Destroying app "api"`) {
			t.Errorf("exit %d\n%s", exitCode, stderr)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("working directory contains %v, %v", entries, err)
		}
	})
	t.Run("an unconfirmed named destroy leaves another project's files and runs alone", func(t *testing.T) {
		deployAPI(t)
		enterExpressApp(t)
		runs := filepath.Join(".ocel", "runs")
		for i := range 10 {
			if err := os.MkdirAll(filepath.Join(runs, strconv.Itoa(i)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		ignore := filepath.Join(".ocel", ".gitignore")
		if err := os.WriteFile(ignore, []byte("custom\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		_, stderr, exitCode := runOcel(t, "destroy", "api", "-p", "fake")
		if exitCode != 1 || !strings.Contains(stderr, "(confirmation_required)") {
			t.Fatalf("exit %d\n%s", exitCode, stderr)
		}
		if raw, err := os.ReadFile(ignore); err != nil || string(raw) != "custom\n" {
			t.Errorf("local .gitignore = %q, %v", raw, err)
		}
		if entries, err := os.ReadDir(runs); err != nil || len(entries) != 10 || entries[0].Name() != "0" {
			t.Errorf("local runs = %v, %v", entries, err)
		}
		cache, err := os.UserCacheDir()
		if err != nil {
			t.Fatal(err)
		}
		_, logPath, ok := strings.Cut(strings.TrimSpace(stderr), "Log:  ")
		if !ok || filepath.Dir(filepath.Dir(logPath)) != filepath.Join(cache, "ocel", "runs") {
			t.Fatalf("expected a log in the user cache, got\n%s", stderr)
		}
		for _, name := range []string{"ocel.log", "trace.json"} {
			if _, err := os.Stat(filepath.Join(filepath.Dir(logPath), name)); err != nil {
				t.Error(err)
			}
		}
	})
	t.Run("a repository mismatch suggests the exact command to run from another directory", func(t *testing.T) {
		deployAPI(t)

		enterExpressApp(t)
		_, stderr, exitCode := runOcel(t, "destroy", "-p", "fake", "--yes")
		if exitCode != 1 || !strings.Contains(stderr, "(name_taken)") || !strings.Contains(stderr, "ocel destroy api -p fake") {
			t.Fatalf("exit %d\n%s", exitCode, stderr)
		}
		if err := os.WriteFile("ocel.json", []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, stderr, exitCode = runOcel(t, "destroy", "-p", "fake", "api", "--yes")
		if exitCode != 0 || !strings.Contains(stderr, `✓ Destroying app "api"`) {
			t.Errorf("exit %d\n%s", exitCode, stderr)
		}
	})
	t.Run("the argument must be one exact deployed project name", func(t *testing.T) {
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		for _, args := range [][]string{{""}, {"API"}, {"api/"}, {"api", "web"}} {
			_, stderr, exitCode := runOcel(t, append([]string{"destroy", "-p", "fake", "--yes"}, args...)...)
			if exitCode != 2 || !strings.Contains(stderr, "(invalid_usage)") {
				t.Errorf("%q: exit %d\n%s", args, exitCode, stderr)
			}
		}
	})
	t.Run("a named project requires a provider even inside a configured project", func(t *testing.T) {
		useOnlyTheFakeProvider(t)
		t.Chdir(t.TempDir())
		if err := os.WriteFile("ocel.json", []byte(`{"provider":"fake"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, stderr, exitCode := runOcel(t, "destroy", "api"); exitCode != 1 || !strings.Contains(stderr, "no provider specified") {
			t.Errorf("exit %d\n%s", exitCode, stderr)
		}
	})
	t.Run("asks unless told not to", func(t *testing.T) {
		deployAPI(t)

		_, stderr, exitCode := runOcel(t, "destroy", "-p", "fake")
		if exitCode != 1 || !strings.Contains(stderr, "  - fake:memory:App  https://api-production-api.example\n") || !strings.Contains(stderr, "(confirmation_required)\nHint: pass --yes") {
			t.Errorf("exit %d\n%s", exitCode, stderr)
		}

		stdout, stderr, exitCode := runOcel(t, "destroy", "-p", "fake", "--yes")
		if exitCode != 0 || stdout != "" || !strings.Contains(stderr, `✓ Destroying app "api"`) || !strings.Contains(stderr, "  - fake:memory:App") {
			t.Errorf("exit %d, stdout %q\n%s", exitCode, stdout, stderr)
		}

		_, stderr, exitCode = runOcel(t, "destroy", "-p", "fake")
		if exitCode != 0 || !strings.Contains(stderr, `! project "api" isn't deployed`) {
			t.Errorf("exit %d\n%s", exitCode, stderr)
		}
	})
	t.Run("an agent cannot destroy", func(t *testing.T) {
		deployAPI(t)

		for _, tc := range []struct {
			args    []string
			command string
		}{
			{[]string{"destroy", "-p", "fake"}, "ocel destroy"},
			{[]string{"destroy", "-p", "fake", "--yes"}, "ocel destroy"},
			{[]string{"destroy", "api", "-p", "fake", "--yes"}, "ocel destroy api -p fake"},
		} {
			t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
				t.Setenv("CLAUDECODE", "1")
				_, stderr, exitCode := runOcel(t, tc.args...)
				want := "(confirmation_required)\nHint: ask a person to run " + tc.command + " in their own terminal\n"
				if exitCode != 1 || !strings.Contains(stderr, "  - fake:memory:App  https://api-production-api.example\n") || !strings.Contains(stderr, want) {
					t.Errorf("exit %d\n%s", exitCode, stderr)
				}
			})
		}

		_, stderr, exitCode := runOcel(t, "destroy", "-p", "fake", "--yes")
		if exitCode != 0 || !strings.Contains(stderr, `✓ Destroying app "api"`) {
			t.Errorf("a person's destroy: exit %d\n%s", exitCode, stderr)
		}
	})
	t.Run("needs no framework", func(t *testing.T) {
		runAsAPerson(t)
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		for _, file := range []string{"ocel.json", "index.js"} {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		}
		if _, stderr, exitCode := runOcel(t, "destroy", "-p", "fake", "--yes"); exitCode != 0 {
			t.Errorf("exit %d\n%s", exitCode, stderr)
		}
	})
}
