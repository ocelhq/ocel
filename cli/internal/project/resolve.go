package project

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/framework"
	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
)

type ResolveOptions struct {
	Dir      string
	Provider string
}

func Resolve(opts ResolveOptions) (Project, error) {
	p, cfg, files, err := identify(opts)
	if err != nil {
		return Project{}, err
	}
	detection, err := framework.Detect(files, cfg.Framework)
	if err != nil {
		return Project{}, err
	}
	p.Apps[0].Framework, p.Apps[0].Evidence = detection.Framework, detection.Evidence
	return p, nil
}

func Identify(opts ResolveOptions) (Project, error) {
	p, _, _, err := identify(opts)
	return p, err
}

func identify(opts ResolveOptions) (Project, config, source.Dir, error) {
	dir, err := resolveDir(opts.Dir)
	if err != nil {
		return Project{}, config{}, source.Dir{}, failure.New(failure.InvalidDirectory, "can't use the project directory").WithHint("run ocel in the directory of an app").WithCause(err)
	}

	cfg, err := readConfig(dir)
	if err != nil {
		return Project{}, config{}, source.Dir{}, err
	}
	files, err := source.Read(dir)
	if err != nil {
		return Project{}, config{}, source.Dir{}, err
	}
	name, err := appName(cfg.Name, files)
	if err != nil {
		return Project{}, config{}, source.Dir{}, err
	}

	app := App{Dir: dir, Name: name, NameIsGuessed: cfg.Name == "", Entrypoint: cfg.Entrypoint}
	return Project{Dir: dir, Apps: []App{app}, Provider: resolveProvider(opts.Provider, cfg.Provider)}, cfg, files, nil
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
