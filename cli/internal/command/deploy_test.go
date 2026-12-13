package command

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/clierror"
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

func TestRefusalsCarryACodeAndAHint(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		code clierror.Code
		hint string
	}{
		"no provider":         {[]string{"deploy"}, clierror.NoProvider, "use --provider (available: aws)"},
		"unknown provider":    {[]string{"deploy", "-p", "gcp"}, clierror.UnknownProvider, "available: aws"},
		"unknown command":     {[]string{"deplo"}, clierror.InvalidUsage, "run ocel --help"},
		"unknown flag":        {[]string{"deploy", "--prod"}, clierror.InvalidUsage, "run ocel deploy --help"},
		"unexpected argument": {[]string{"deploy", "web"}, clierror.InvalidUsage, "run ocel deploy --help"},
	} {
		t.Run(name, func(t *testing.T) {
			enterExpressApp(t)
			var coded *clierror.Error
			if err := runOcel(t, tc.args...); !errors.As(err, &coded) || coded.Code != tc.code || coded.Hint != tc.hint {
				t.Fatalf("got %#v, want code %s and hint %q", err, tc.code, tc.hint)
			}
		})
	}
}
