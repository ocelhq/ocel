package project

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/framework"
	"github.com/ocelhq/ocel/cli/internal/source"
)

var notNameChars = regexp.MustCompile(`[^a-z0-9]+`)

func resolveName(dir string) (string, error) {
	files, err := source.Read(dir)
	if err != nil {
		return "", err
	}
	return nameOf(files)
}

func resolveApps(projectDir string, configured []appConfig) ([]App, error) {
	if len(configured) == 0 {
		configured = []appConfig{{}}
	}

	var apps []App
	seen := map[string]bool{}
	for _, cfg := range configured {
		app, err := resolveApp(projectDir, cfg)
		if err != nil {
			return nil, err
		}
		if seen[app.Name] {
			return nil, fmt.Errorf("two apps are named %q; give each a different \"name\" in %s", app.Name, configFile)
		}
		seen[app.Name] = true
		apps = append(apps, app)
	}
	return apps, nil
}

func resolveApp(projectDir string, cfg appConfig) (App, error) {
	dir, err := appDir(projectDir, cfg.Path)
	if err != nil {
		return App{}, err
	}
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
		Dir:        dir,
		Name:       name,
		Framework:  detection.Framework,
		Evidence:   detection.Evidence,
		Entrypoint: cfg.Entrypoint,
	}, nil
}

func appDir(projectDir, path string) (string, error) {
	if path == "" {
		return projectDir, nil
	}
	if !filepath.IsLocal(path) {
		return "", fmt.Errorf("app path %q in %s is outside the project", path, configFile)
	}
	dir, err := resolveDir(filepath.Join(projectDir, path))
	if err != nil {
		return "", fmt.Errorf("app path %q in %s: %w", path, configFile, err)
	}
	return dir, nil
}

func appName(configured string, files source.Dir) (string, error) {
	if configured != "" {
		return normalizeName(configured)
	}
	return nameOf(files)
}

func nameOf(files source.Dir) (string, error) {
	if files.Package.Name != "" {
		return normalizeName(files.Package.Name)
	}
	return normalizeName(filepath.Base(files.Path))
}

func normalizeName(raw string) (string, error) {
	name := strings.Trim(notNameChars.ReplaceAllString(strings.ToLower(raw), "-"), "-")
	if name == "" {
		return "", fmt.Errorf("name %q has no letters or digits", raw)
	}
	return name, nil
}
