package userconfig

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func useTemporaryHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, home)
	}
}

func TestCommandsRunningAtOnceAgreeOnTheInstallID(t *testing.T) {
	useTemporaryHome(t)
	ids := make([]string, 16)
	var group sync.WaitGroup
	for i := range ids {
		group.Go(func() { ids[i], _ = EnsureInstallID() })
	}
	group.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("got %v", ids)
		}
	}
}

func TestSettingsItDoesNotKnowAreKept(t *testing.T) {
	useTemporaryHome(t)
	if err := Update(func(s Settings) { s["other"] = json.RawMessage(`"kept"`) }); err != nil {
		t.Fatal(err)
	}
	if err := MarkDeployed(); err != nil {
		t.Fatal(err)
	}
	if got := Read(); string(got["other"]) != `"kept"` || !HasDeployed() {
		t.Errorf("got %v", got)
	}
}

func TestACorruptSettingsFileIsReplaced(t *testing.T) {
	useTemporaryHome(t)
	dir, err := EnsureDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, settingsFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, err := EnsureInstallID(); err != nil || id == "" {
		t.Errorf("got %q, %v", id, err)
	}
}

func TestTheProjectHashKeyStaysTheSame(t *testing.T) {
	useTemporaryHome(t)
	first, err := EnsureProjectHashKey()
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := EnsureProjectHashKey(); len(first) != hashKeyBytes || !bytes.Equal(first, again) {
		t.Errorf("got %x, then %x", first, again)
	}
}
