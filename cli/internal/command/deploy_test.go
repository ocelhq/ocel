package command

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/terminal"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/fake"
)

func runOcel(t *testing.T, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	var out, log strings.Builder
	screen := terminal.Open(&log)
	defer screen.Close()
	exitCode = Execute(t.Context(), args, &out, screen)
	return out.String(), log.String(), exitCode
}

func useOnlyTheFakeProvider(t *testing.T) {
	t.Helper()
	real := providers
	p := fake.New()
	providers = map[string]provider.Definition{"fake": {
		Computes: []provider.Compute{provider.Serverless},
		Open:     func(context.Context, json.RawMessage) (provider.Provider, error) { return p, nil },
	}}
	t.Cleanup(func() { providers = real })
}

func enterExpressApp(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	for name, content := range map[string]string{
		"package.json":                      `{"name": "api", "type": "module"}`,
		"index.js":                          `import express from "express"; express().listen(3000)`,
		"node_modules/express/package.json": `{"main": "index.js"}`,
		"node_modules/express/index.js":     `module.exports = () => require("http").createServer()`,
		"ocel.json":                         `{"framework": "express"}`,
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeploy(t *testing.T) {
	t.Run("only empty values from the production file stop the deploy", func(t *testing.T) {
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		if err := os.WriteFile(".env", []byte("LOCAL_ONLY="), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(".env.production", []byte("ZZZ=\nFOO=\"\"\nTOKEN=private"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, stderr, exitCode := runOcel(t, "deploy", "-p", "fake")
		want := `app "api" has empty environment variables: FOO, ZZZ (variables_refused)`
		if exitCode == 0 || !strings.Contains(stderr, want) || !strings.Contains(stderr, "remove them from .env.production") || strings.Contains(stderr, "private") || strings.Contains(stderr, "LOCAL_ONLY") {
			t.Fatalf("exit %d\n%s", exitCode, stderr)
		}
	})
	t.Run("prints only the URL to stdout", func(t *testing.T) {
		for _, flag := range []string{"--provider", "-p"} {
			t.Run(flag, func(t *testing.T) {
				useOnlyTheFakeProvider(t)
				enterExpressApp(t)
				stdout, stderr, exitCode := runOcel(t, "deploy", flag, "fake")
				if exitCode != 0 {
					t.Fatalf("exit %d\n%s", exitCode, stderr)
				}
				if want := "https://api-production-api.example\n"; stdout != want {
					t.Errorf("stdout = %q, want %q", stdout, want)
				}
			})
		}
	})
	t.Run("refusals carry a code and a hint", func(t *testing.T) {
		useOnlyTheFakeProvider(t)
		for name, tc := range map[string]struct {
			args []string
			code failure.Code
			hint string
		}{
			"no provider":         {[]string{"deploy"}, failure.NoProvider, "use --provider (available: fake)"},
			"unknown provider":    {[]string{"deploy", "-p", "gcp"}, failure.UnknownProvider, "available: fake"},
			"unknown command":     {[]string{"deplo"}, failure.InvalidUsage, "run ocel --help"},
			"unknown flag":        {[]string{"deploy", "--prod"}, failure.InvalidUsage, "run ocel deploy --help"},
			"unexpected argument": {[]string{"deploy", "web"}, failure.InvalidUsage, "run ocel deploy --help"},
		} {
			t.Run(name, func(t *testing.T) {
				enterExpressApp(t)
				_, stderr, _ := runOcel(t, tc.args...)
				if want := fmt.Sprintf("(%s)\nHint: %s\n", tc.code, tc.hint); !strings.HasSuffix(stderr, want) {
					t.Errorf("got %q, want it to end in %q", stderr, want)
				}
			})
		}
	})
	t.Run("a failed deploy shows the program's own error and where the log is", func(t *testing.T) {
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		if err := os.WriteFile("package.json", []byte(`{"type": "module", "scripts": {"build": "node -e \"console.error('cannot find db'); process.exit(2)\""}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, exitCode := runOcel(t, "deploy", "-p", "fake")
		if exitCode != 1 || stdout != "" {
			t.Errorf("exit %d, stdout %q", exitCode, stdout)
		}
		match := regexp.MustCompile(`(?s)✗ Building app "\S+"  \S+s\n.*  cannot find db\n\nError: npm run build failed: exit status 2 \(build_failed\)\nHint: .*\nLog:  (\S+)\n$`).FindStringSubmatch(stderr)
		if match == nil {
			t.Fatalf("got\n%s", stderr)
		}
		log, err := os.ReadFile(match[1])
		if err != nil || !strings.Contains(string(log), "cannot find db") {
			t.Errorf("the log holds %q, %v", log, err)
		}
		if filepath.IsAbs(match[1]) {
			t.Errorf("%s is not relative to the directory ocel ran in", match[1])
		}
	})
	t.Run("a crash is reported as a bug with its stack in the log", func(t *testing.T) {
		useOnlyTheFakeProvider(t)
		providers["fake"] = provider.Definition{
			Computes: []provider.Compute{provider.Serverless},
			Open:     func(context.Context, json.RawMessage) (provider.Provider, error) { panic("nil map") },
		}
		enterExpressApp(t)
		_, stderr, exitCode := runOcel(t, "deploy", "-p", "fake")
		match := regexp.MustCompile(`^Error: panic: nil map\nHint: this is a bug in ocel; please report it\nLog:  (\S+)\n$`).FindStringSubmatch(stderr)
		if exitCode != 1 || match == nil {
			t.Fatalf("exit %d, got\n%s", exitCode, stderr)
		}
		if log, _ := os.ReadFile(match[1]); !strings.Contains(string(log), "deploy_test.go") {
			t.Errorf("the log has no stack:\n%s", log)
		}
	})
}
