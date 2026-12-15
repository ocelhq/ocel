package project

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/framework"
	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
)

type Options struct {
	Dir      string
	Provider string
}

func Named(name, providerID string) (Project, error) {
	if normalized, err := normalizeName(name); err != nil || name != normalized {
		return Project{}, failure.New(failure.InvalidUsage, "invalid project name %q", name).
			WithHint("use the exact project name shown by ocel deploy")
	}
	return Project{
		ID:       provider.ProjectID{Name: name, Environment: environment},
		Provider: Provider{ID: providerID},
	}, nil
}

func Identify(opts Options) (Project, error) {
	dir, err := resolveDir(opts.Dir)
	if err != nil {
		return Project{}, failure.New(failure.InvalidDirectory, "can't use the project directory").WithHint("run ocel in the directory of an app").WithCause(err)
	}
	cfg, err := readConfig(dir)
	if err != nil {
		return Project{}, err
	}
	files, err := source.Read(dir)
	if err != nil {
		return Project{}, err
	}
	name, err := projectName(cfg.Name, files)
	if err != nil {
		return Project{}, err
	}
	domains, err := readDomains(cfg.Domains)
	if err != nil {
		return Project{}, err
	}
	id := provider.ProjectID{Name: name, Environment: environment}
	return Project{
		ID:            id,
		NameIsGuessed: cfg.Name == "",
		Dir:           dir,
		Apps:          []App{{ID: provider.AppID{Project: id, Name: name}, Dir: dir, Entrypoint: cfg.Entrypoint, Domains: domains, files: files, configuredFramework: cfg.Framework}},
		Provider:      resolveProvider(opts.Provider, cfg.Provider),
	}, nil
}

func (p *Project) ChooseBuilders(computes []provider.Compute) error {
	for i := range p.Apps {
		if err := p.Apps[i].chooseBuilder(computes[0]); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) chooseBuilder(compute provider.Compute) error {
	a.Compute = compute
	switch compute {
	case provider.Serverless:
		detection, err := framework.Detect(a.files, a.configuredFramework)
		if err != nil {
			return err
		}
		a.Framework, a.Evidence = detection.Framework, detection.Evidence
		a.Builder, err = detection.ServerlessBuilder()
		return err
	default:
		return failure.New(failure.ComputeUnsupported, "ocel can't build for %s yet", compute).WithHint("it builds for serverless")
	}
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
