package repository

import (
	"os/exec"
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

func TestADirectoryWithoutARemoteIsIdentifiedByItsPlace(t *testing.T) {
	one, other := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "-C", one, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := Identify(t.Context(), one)
	if !strings.HasPrefix(got, "local/") || strings.Contains(got, one) {
		t.Errorf("got %q", got)
	}
	if got != Identify(t.Context(), one) || got == Identify(t.Context(), other) {
		t.Error("the identity does not follow the directory")
	}
}
