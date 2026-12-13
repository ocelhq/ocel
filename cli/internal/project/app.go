package project

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/framework"
	"github.com/ocelhq/ocel/cli/internal/source"
)

var notNameChars = regexp.MustCompile(`[^a-z0-9]+`)

func resolveApp(dir string, cfg config) (App, error) {
	files, err := source.Read(dir)
	if err != nil {
		return App{}, err
	}
	detection, err := framework.Detect(files, cfg.Framework)
	if err != nil {
		return App{}, err
	}
	name, err := appName(cfg.Name, files)
	if err != nil {
		return App{}, err
	}
	return App{
		Dir:           dir,
		Name:          name,
		NameIsGuessed: cfg.Name == "",
		Framework:     detection.Framework,
		Evidence:      detection.Evidence,
		Entrypoint:    cfg.Entrypoint,
	}, nil
}

func appName(configured string, files source.Dir) (string, error) {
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
		return "", clierror.New(clierror.InvalidConfig, "name %q has no letters or digits", raw).WithHint("set \"name\" in %s", configFile)
	}
	return name, nil
}
