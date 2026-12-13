package project

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
)

var notNameChars = regexp.MustCompile(`[^a-z0-9]+`)

func projectName(configured string, files source.Dir) (string, error) {
	for _, raw := range []string{configured, files.Package.Name, filepath.Base(files.Path)} {
		if raw != "" {
			return normalizeName(raw)
		}
	}
	return "", nil
}

func normalizeName(raw string) (string, error) {
	name := strings.Trim(notNameChars.ReplaceAllString(strings.ToLower(raw), "-"), "-")
	if name == "" {
		return "", failure.New(failure.InvalidConfig, "name %q has no letters or digits", raw).WithHint("set \"name\" in %s", configFile)
	}
	return name, nil
}
