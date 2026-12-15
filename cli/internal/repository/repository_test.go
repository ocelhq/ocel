package repository

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	for remote, want := range map[string]string{
		"git@github.com:Acme/Web.git":                         "github.com/acme/web",
		"https://github.com/acme/web":                         "github.com/acme/web",
		"https://user:secret-token@github.com/acme/web.git":   "github.com/acme/web",
		"ssh://git@gitlab.example.com:2222/group/sub/web.git": "gitlab.example.com/group/sub/web",
		"../elsewhere": "",
		"":             "",
	} {
		if got := normalize(remote); got != want {
			t.Errorf("normalize(%q) = %q, want %q", remote, got, want)
		}
	}
}

func TestIdentify(t *testing.T) {
	t.Run("a directory without a remote is identified by its place", func(t *testing.T) {
		one, other := t.TempDir(), t.TempDir()
		if out, err := exec.Command("git", "-C", one, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		got := Identify(t.Context(), one)
		if !strings.HasPrefix(got.Name, "local/") || strings.Contains(got.Name, one) || got.Directory != "." {
			t.Errorf("got %q", got)
		}
		if got != Identify(t.Context(), one) || got == Identify(t.Context(), other) {
			t.Error("the identity does not follow the directory")
		}
	})
	t.Run("two directories of a repository are told apart", func(t *testing.T) {
		root := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/shop.git"}} {
			if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		}
		for directory, want := range map[string]string{".": "github.com/acme/shop", "apps/api": "github.com/acme/shop/apps/api"} {
			dir := filepath.Join(root, directory)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if got := Identify(t.Context(), dir); got.Directory != directory || got.String() != want {
				t.Errorf("got %+v, want %s", got, want)
			}
		}
	})
}
