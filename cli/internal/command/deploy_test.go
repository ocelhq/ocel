package command

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/fake"
)

func runOcel(t *testing.T, args ...string) (stdout string, err error) {
	t.Helper()
	var out, log bytes.Buffer
	cmd := newRootCmd()
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(&log)
	err = cmd.ExecuteContext(t.Context())
	t.Log(log.String())
	return out.String(), err
}

func useOnlyTheFakeProvider(t *testing.T) {
	t.Helper()
	real := providers
	providers = map[string]provider.Open{"fake": func(context.Context, provider.Settings) (provider.Provider, error) { return fake.New(), nil }}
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

func TestDeployPrintsOnlyTheURLToStdout(t *testing.T) {
	useOnlyTheFakeProvider(t)
	for _, flag := range []string{"--provider", "-p"} {
		t.Run(flag, func(t *testing.T) {
			enterExpressApp(t)
			stdout, err := runOcel(t, "deploy", flag, "fake")
			if err != nil {
				t.Fatal(err)
			}
			if want := "https://api-production.example\n"; stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
		})
	}
}

func TestRefusalsCarryACodeAndAHint(t *testing.T) {
	useOnlyTheFakeProvider(t)
	for name, tc := range map[string]struct {
		args []string
		code clierror.Code
		hint string
	}{
		"no provider":         {[]string{"deploy"}, clierror.NoProvider, "use --provider (available: fake)"},
		"unknown provider":    {[]string{"deploy", "-p", "gcp"}, clierror.UnknownProvider, "available: fake"},
		"unknown command":     {[]string{"deplo"}, clierror.InvalidUsage, "run ocel --help"},
		"unknown flag":        {[]string{"deploy", "--prod"}, clierror.InvalidUsage, "run ocel deploy --help"},
		"unexpected argument": {[]string{"deploy", "web"}, clierror.InvalidUsage, "run ocel deploy --help"},
	} {
		t.Run(name, func(t *testing.T) {
			enterExpressApp(t)
			var coded *clierror.Error
			if _, err := runOcel(t, tc.args...); !errors.As(err, &coded) || coded.Code != tc.code || coded.Hint != tc.hint {
				t.Fatalf("got %#v, want code %s and hint %q", err, tc.code, tc.hint)
			}
		})
	}
}
