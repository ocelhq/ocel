package source

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/ocelhq/ocel/pkg/failure"
)

type Dir struct {
	Path    string
	Package PackageJSON
}

type PackageJSON struct {
	Ocel struct {
		External []string `json:"external"`
	} `json:"ocel"`
	Name            string            `json:"name"`
	Main            string            `json:"main"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func Read(path string) (Dir, error) {
	dir := Dir{Path: path}
	manifest := filepath.Join(path, "package.json")
	raw, err := os.ReadFile(manifest)
	if errors.Is(err, fs.ErrNotExist) {
		return dir, nil
	}
	if err != nil {
		return Dir{}, err
	}
	if err := json.Unmarshal(raw, &dir.Package); err != nil {
		return Dir{}, failure.New(failure.InvalidConfig, "can't read %s", manifest).WithHint("fix the JSON in it").WithCause(err)
	}
	return dir, nil
}

func (d Dir) DependsOn(name string) bool {
	_, runtime := d.Package.Dependencies[name]
	_, dev := d.Package.DevDependencies[name]
	return runtime || dev
}

func (d Dir) Has(file string) bool {
	if !filepath.IsLocal(file) {
		return false
	}
	info, err := os.Stat(filepath.Join(d.Path, file))
	return err == nil && info.Mode().IsRegular()
}

func (d Dir) Existing(files []string) []string {
	var found []string
	for _, file := range files {
		if d.Has(file) {
			found = append(found, file)
		}
	}
	return found
}

func (d Dir) SplitByImport(files []string, packages ...string) (importing, others []string) {
	for _, file := range d.Existing(files) {
		if d.importsAny(file, packages) {
			importing = append(importing, file)
		} else {
			others = append(others, file)
		}
	}
	return importing, others
}

func (d Dir) importsAny(file string, packages []string) bool {
	content, err := os.ReadFile(filepath.Join(d.Path, file))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(packages, func(name string) bool {
		return regexp.MustCompile(`(?:from|require|import)\s*(?:\(\s*)?["']` + regexp.QuoteMeta(name) + `["']`).Match(content)
	})
}
