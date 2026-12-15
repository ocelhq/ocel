package dotocel

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCreate(t *testing.T) {
	t.Run("git never sees what is in it", func(t *testing.T) {
		dir := t.TempDir()
		if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if err := Create(dir); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{Output(dir, "web"), Runs(dir)} {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, "file"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if seen, err := exec.Command("git", "-C", dir, "status", "--porcelain", "--untracked-files=all").CombinedOutput(); err != nil || len(seen) > 0 {
			t.Errorf("git sees %s, %v", seen, err)
		}
	})
}
