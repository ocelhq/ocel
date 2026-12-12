package command

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/deploy"
)

func runOcel(t *testing.T, args ...string) error {
	t.Helper()
	cmd := newRootCmd()
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	return cmd.ExecuteContext(t.Context())
}

func enterExpressApp(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	for name, content := range map[string]string{
		"package.json":                      `{"name": "api", "dependencies": {"express": "5"}}`,
		"index.js":                          `import express from "express"; express().listen(3000)`,
		"node_modules/express/package.json": `{"main": "index.js"}`,
		"node_modules/express/index.js":     `module.exports = () => require("http").createServer()`,
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeployAcceptsProvider(t *testing.T) {
	for _, flag := range []string{"--provider", "-p"} {
		t.Run(flag, func(t *testing.T) {
			enterExpressApp(t)
			if err := runOcel(t, "deploy", flag, "aws"); !errors.Is(err, deploy.ErrNotImplemented) {
				t.Fatalf("got %v, want ErrNotImplemented", err)
			}
		})
	}
}

func TestDeployWithoutProviderNamesTheFlag(t *testing.T) {
	enterExpressApp(t)
	err := runOcel(t, "deploy")
	want := "no provider specified; use --provider (available: aws)"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %s", err, want)
	}
}
