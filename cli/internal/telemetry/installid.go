package telemetry

import (
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

func installID() (id string, isNew bool, err error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", false, err
	}
	path := filepath.Join(config, "ocel", "install-id")
	if raw, err := os.ReadFile(path); err == nil {
		if stored, err := uuid.ParseBytes(raw); err == nil {
			return stored.String(), false, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", false, err
	}
	id = uuid.NewString()
	return id, true, os.WriteFile(path, []byte(id), 0o600)
}
