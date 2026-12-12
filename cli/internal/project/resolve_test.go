package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func nextApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "package.json", `{"name": "web", "dependencies": {"next": "16"}}`)
	return dir
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestResolve(t *testing.T) {
	dir := nextApp(t)

	p, err := Resolve(ResolveOptions{Dir: dir, Provider: ProviderIDAWS})
	if err != nil {
		t.Fatal(err)
	}
	if p.Dir != dir {
		t.Errorf("Dir = %q, want %q", p.Dir, dir)
	}
	if p.Provider == nil || p.Provider.ID != ProviderIDAWS {
		t.Errorf("Provider = %+v, want %s", p.Provider, ProviderIDAWS)
	}
}

func TestResolveMakesDirAbsolute(t *testing.T) {
	t.Chdir(nextApp(t))
	want, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	p, err := Resolve(ResolveOptions{Dir: "."})
	if err != nil {
		t.Fatal(err)
	}
	if p.Dir != want {
		t.Errorf("Dir = %q, want %q", p.Dir, want)
	}
}

func TestResolveWithoutProvider(t *testing.T) {
	p, err := Resolve(ResolveOptions{Dir: nextApp(t)})
	if err != nil {
		t.Fatal(err)
	}
	if p.Provider != nil {
		t.Errorf("Provider = %+v, want nil", p.Provider)
	}
}

func TestResolveRejectsUnknownProvider(t *testing.T) {
	if _, err := Resolve(ResolveOptions{Dir: t.TempDir(), Provider: "gcp"}); err == nil {
		t.Fatal("got nil, want an error")
	}
}

func TestResolveRejectsInvalidDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for name, dir := range map[string]string{
		"empty":           "",
		"missing":         filepath.Join(t.TempDir(), "missing"),
		"not a directory": file,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Resolve(ResolveOptions{Dir: dir})
			if err == nil {
				t.Fatal("got nil, want an error")
			}
			if name == "missing" && !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("got %v, want fs.ErrNotExist", err)
			}
		})
	}
}
