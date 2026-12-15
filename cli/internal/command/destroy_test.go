package command

import (
	"os"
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

func TestDestroy(t *testing.T) {
	t.Run("asks unless told not to", func(t *testing.T) {
		runAsAPerson(t)
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		if _, stderr, exitCode := runOcel(t, "deploy", "-p", "fake"); exitCode != 0 {
			t.Fatalf("exit %d\n%s", exitCode, stderr)
		}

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
		runAsAPerson(t)
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		if _, stderr, exitCode := runOcel(t, "deploy", "-p", "fake"); exitCode != 0 {
			t.Fatalf("exit %d\n%s", exitCode, stderr)
		}

		for _, args := range [][]string{{"destroy", "-p", "fake"}, {"destroy", "-p", "fake", "--yes"}} {
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				t.Setenv("CLAUDECODE", "1")
				_, stderr, exitCode := runOcel(t, args...)
				if exitCode != 1 || !strings.Contains(stderr, "  - fake:memory:App  https://api-production-api.example\n") || !strings.Contains(stderr, "(confirmation_required)\nHint: ask a person to run ocel destroy in their own terminal\n") {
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
