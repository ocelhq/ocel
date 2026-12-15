package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func expressApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "package.json", `{"name": "web", "dependencies": {"express": "5"}}`)
	write(t, dir, "index.js", `import "express"`)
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

func TestIdentify(t *testing.T) {
	t.Run("identifies an Express app", func(t *testing.T) {
		dir := expressApp(t)

		p, err := Identify(Options{Dir: dir, Provider: "aws"})
		if err != nil {
			t.Fatal(err)
		}
		if p.Dir != dir {
			t.Errorf("Dir = %q, want %q", p.Dir, dir)
		}
		if p.Provider.ID != "aws" {
			t.Errorf("Provider = %+v, want aws", p.Provider)
		}
	})
	t.Run("makes the directory absolute", func(t *testing.T) {
		t.Chdir(expressApp(t))
		want, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}

		p, err := Identify(Options{Dir: ".", Provider: "aws"})
		if err != nil {
			t.Fatal(err)
		}
		if p.Dir != want {
			t.Errorf("Dir = %q, want %q", p.Dir, want)
		}
	})
	t.Run("rejects a directory that isn't one", func(t *testing.T) {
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
				_, err := Identify(Options{Dir: dir})
				if err == nil {
					t.Fatal("got nil, want an error")
				}
				if name == "missing" && !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("got %v, want fs.ErrNotExist", err)
				}
			})
		}
	})
}
