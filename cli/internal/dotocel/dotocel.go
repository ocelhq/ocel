package dotocel

import (
	"os"
	"path/filepath"
)

func Path(projectDir string) string { return filepath.Join(projectDir, ".ocel") }

func Output(projectDir, app string) string { return filepath.Join(Path(projectDir), "output", app) }

func Runs(projectDir string) string { return filepath.Join(Path(projectDir), "runs") }

func Create(projectDir string) error {
	if err := os.MkdirAll(Path(projectDir), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(Path(projectDir), ".gitignore"), []byte("*\n"), 0o644)
}
