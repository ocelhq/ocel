package command

import (
	"os"
	"strings"
	"testing"
)

func TestDestroyAsksUnlessToldNotTo(t *testing.T) {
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
}

func TestDestroyNeedsNoFramework(t *testing.T) {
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
}
