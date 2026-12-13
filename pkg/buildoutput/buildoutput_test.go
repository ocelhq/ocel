package buildoutput

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadReturnsWhatWriteWrote(t *testing.T) {
	dir := t.TempDir()
	want := Function{Runtime: RuntimeNode24, Handler: "apps/api/dist/main.js", LauncherType: "Nodejs", WorkingDirectory: "apps/api"}
	if err := Write(dir, want); err != nil {
		t.Fatal(err)
	}
	handler := filepath.Join(FunctionDir(dir), "apps", "api", "dist", "main.js")
	if err := os.MkdirAll(filepath.Dir(handler), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(handler, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Read(dir)
	if err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}

func TestReadRefusesABrokenOutput(t *testing.T) {
	for name, tc := range map[string]struct {
		function Function
		err      string
	}{
		"a handler that is missing":      {Function{Handler: "index.js"}, "no handler"},
		"a handler outside the function": {Function{Handler: "../index.js"}, "outside the function"},
		"a directory outside it":         {Function{Handler: "index.js", WorkingDirectory: "../.."}, "outside the function"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := Write(dir, tc.function); err != nil {
				t.Fatal(err)
			}
			if _, err := Read(dir); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("err = %v, want one containing %q", err, tc.err)
			}
		})
	}
}
