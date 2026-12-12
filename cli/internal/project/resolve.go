package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type ResolveOptions struct {
	Dir      string
	Provider ProviderID
}

func Resolve(opts ResolveOptions) (Project, error) {
	dir, err := resolveDir(opts.Dir)
	if err != nil {
		return Project{}, fmt.Errorf("project directory: %w", err)
	}

	cfg, err := readConfig(dir)
	if err != nil {
		return Project{}, err
	}

	provider, err := resolveProvider(opts.Provider, cfg.Provider)
	if err != nil {
		return Project{}, err
	}

	name, err := resolveName(dir)
	if err != nil {
		return Project{}, err
	}

	apps, err := resolveApps(dir, cfg.Apps)
	if err != nil {
		return Project{}, err
	}

	return Project{Dir: dir, Name: name, Apps: apps, Provider: provider}, nil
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
		return "", fmt.Errorf("%s is not a directory", abs)
	}
	return abs, nil
}

func resolveProvider(requested ProviderID, configured *providerConfig) (*Provider, error) {
	var provider Provider
	if configured != nil {
		provider = Provider{ID: configured.ID, Options: configured.Options}
	}
	if requested != "" && requested != provider.ID {
		provider = Provider{ID: requested}
	}

	if configured == nil && requested == "" {
		return nil, nil
	}
	if err := provider.ID.Validate(); err != nil {
		return nil, err
	}
	return &provider, nil
}
