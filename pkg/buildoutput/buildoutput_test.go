package buildoutput

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	t.Run("returns what Write wrote", func(t *testing.T) {
		dir := t.TempDir()
		want := Output{
			Function: Function{Runtime: RuntimeNode24, Handler: "apps/api/dist/main.js", LauncherType: "Nodejs", WorkingDirectory: "apps/api", MaxDuration: 60},
			Static:   []StaticFile{{Path: "_next/static/app.js", ContentType: "application/javascript"}, {Path: "logo", ContentType: "image/svg+xml"}},
			Edge: &Edge{
				Immutable: []string{"/_next/static/"},
				Never:     []Rule{{Path: "^/admin", Missing: []Condition{{Type: "cookie", Key: "session"}}}},
			},
		}
		if err := Write(dir, want); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(FunctionDir(dir), "apps", "api", "dist", "main.js"))
		write(t, filepath.Join(StaticDir(dir), "_next", "static", "app.js"))
		write(t, filepath.Join(StaticDir(dir), "logo"))

		got, err := Read(dir)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, %v, want %+v", got, err, want)
		}
	})
	t.Run("refuses a broken output", func(t *testing.T) {
		for name, tc := range map[string]struct {
			function Function
			err      string
		}{
			"a handler that is missing":      {Function{Handler: "index.js"}, "no handler"},
			"a handler outside the function": {Function{Handler: "../index.js"}, "outside the function"},
			"a directory outside it":         {Function{Handler: "index.js", WorkingDirectory: "../.."}, "outside the function"},
			"a link to outside it":           {Function{Handler: "index.js", Links: map[string]string{"node_modules/x": "../../x"}}, "outside the function"},
		} {
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				if err := Write(dir, Output{Function: tc.function}); err != nil {
					t.Fatal(err)
				}
				if _, err := Read(dir); err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Errorf("err = %v, want one containing %q", err, tc.err)
				}
			})
		}
	})
	t.Run("refuses a missing static file", func(t *testing.T) {
		dir := t.TempDir()
		write(t, filepath.Join(FunctionDir(dir), "index.js"))
		if err := Write(dir, Output{Function: Function{Handler: "index.js"}, Static: []StaticFile{{Path: "logo.svg"}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(dir); err == nil || !strings.Contains(err.Error(), "missing a static file") {
			t.Errorf("err = %v, want one about the static file", err)
		}
	})
}

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}
