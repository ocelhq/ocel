package node

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func nearestPackageIsModule(dir string) bool {
	found, ok := findUp(dir, "package.json")
	if !ok {
		return false
	}
	var manifest struct {
		Type string `json:"type"`
	}
	raw, err := os.ReadFile(filepath.Join(found, "package.json"))
	return err == nil && json.Unmarshal(raw, &manifest) == nil && manifest.Type == "module"
}
