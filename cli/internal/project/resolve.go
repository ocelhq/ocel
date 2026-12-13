package project

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/ocelhq/ocel/pkg/failure"
)

type ResolveOptions struct {
	Dir      string
	Provider string
}

func Resolve(opts ResolveOptions) (Project, error) {
	dir, err := resolveDir(opts.Dir)
	if err != nil {
		return Project{}, failure.New(failure.InvalidDirectory, "can't use the project directory").WithHint("run ocel in the directory of an app").WithCause(err)
	}

	cfg, err := readConfig(dir)
	if err != nil {
		return Project{}, err
	}

	app, err := resolveApp(dir, cfg)
	if err != nil {
		return Project{}, err
	}

	return Project{Dir: dir, Apps: []App{app}, Provider: resolveProvider(opts.Provider, cfg.Provider)}, nil
}

func resolveDir(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("not specified")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New(abs + " is not a directory")
	}
	return abs, nil
}

func resolveProvider(requested string, configured *providerConfig) Provider {
	if configured != nil && (requested == "" || requested == configured.ID) {
		return Provider{ID: configured.ID, Options: configured.Options}
	}
	return Provider{ID: requested}
}
