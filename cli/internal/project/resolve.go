package project

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/clierror"
)

type ResolveOptions struct {
	Dir      string
	Provider ProviderID
}

func Resolve(opts ResolveOptions) (Project, error) {
	dir, err := resolveDir(opts.Dir)
	if err != nil {
		return Project{}, clierror.New(clierror.InvalidDirectory, "can't use the project directory").WithCause(err)
	}

	cfg, err := readConfig(dir)
	if err != nil {
		return Project{}, err
	}

	provider, err := resolveProvider(opts.Provider, cfg.Provider)
	if err != nil {
		return Project{}, err
	}

	app, err := resolveApp(dir, cfg)
	if err != nil {
		return Project{}, err
	}

	return Project{Dir: dir, Apps: []App{app}, Provider: provider}, nil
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

func resolveProvider(requested ProviderID, configured *providerConfig) (Provider, error) {
	var provider Provider
	if configured != nil {
		provider = Provider{ID: configured.ID, Options: configured.Options}
	}
	if requested != "" && requested != provider.ID {
		provider = Provider{ID: requested}
	}
	if provider.ID == "" {
		return Provider{}, clierror.New(clierror.NoProvider, "no provider specified").
			WithHint("use --provider (available: %s)", AvailableProviders())
	}
	return provider, provider.ID.Validate()
}
