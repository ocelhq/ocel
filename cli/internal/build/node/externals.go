package node

import (
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
)

const nodeModules = "/node_modules/"

var (
	macOSOnly        = []string{"fsevents"}
	installedPackage = regexp.MustCompile(nodeModules + `(?:@[^/]+/)?[^/]+`)
	packageName      = regexp.MustCompile(`^(?:@[\w.-]+/)?[\w-][\w.-]*`)
	versionNumber    = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[\w.-]+)?(?:\+[\w.-]+)?$`)
	nativeExternals  = []string{
		"sharp", "libsql", "@next/safe-image-optimization", "@node-rs/argon2", "@node-rs/bcrypt",
		"argon2", "bcrypt", "bufferutil", "sodium-native", "utf-8-validate",
	}
	defaultExternals = slices.Concat(nativeExternals, []string{"pino", "pino-pretty"})
)

type externals map[string]string

func configuredExternals(dir source.Dir) (externals, error) {
	for _, name := range macOSOnly {
		if _, required := dir.Package.Dependencies[name]; required || slices.Contains(dir.Package.Ocel.External, name) {
			return nil, failure.New(failure.NativeModuleIncompatible, "%s only runs on macOS", name).WithHint("make it optional and skip it on Linux")
		}
	}
	versions := externals{}
	for _, name := range dir.Package.Ocel.External {
		if name == "" || packageName.FindString(name) != name {
			return nil, failure.New(failure.InvalidConfig, "invalid external package %q", name).WithHint("use package names in package.json's ocel.external")
		}
		path := filepath.Join("node_modules", filepath.FromSlash(name), "package.json")
		root, ok := findUp(dir.Path, path)
		if !ok {
			return nil, failure.New(failure.DependenciesMissing, "can't find external package %s", name).WithHint("install it in the app first")
		}
		if err := versions.add(name, filepath.Join(root, path)); err != nil {
			return nil, err
		}
	}
	return versions, nil
}

func (e externals) includes(name string) bool {
	return e[name] != "" || slices.Contains(defaultExternals, name)
}

func (e externals) excludedFromBundleTrace() []string {
	return append(slices.Collect(maps.Keys(e)), macOSOnly...)
}

func (e externals) traceBoundaries() []string {
	return append(e.excludedFromBundleTrace(), defaultExternals...)
}

func (e externals) add(name, path string) error {
	manifest, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	var p struct {
		Name, Version string
		Private       bool
	}
	if err := readJSON(manifest, &p); err != nil {
		return err
	}
	if p.Private || p.Name != name || !versionNumber.MatchString(p.Version) || !strings.Contains(filepath.ToSlash(manifest), "/node_modules/") {
		return failure.New(failure.NativeModuleIncompatible, "can't install %s as an external package", name).WithHint("use a published package with an exact version")
	}
	if old := e[name]; old != "" && old != p.Version {
		return failure.New(failure.NativeModuleIncompatible, "%s needs two versions, %s and %s", name, old, p.Version).WithHint("use the same external package version throughout the app")
	}
	e[name] = p.Version
	return nil
}

func (e externals) filterTrace(files, defaults []string) ([]string, error) {
	defaults = slices.Clip(defaults)
	for _, file := range files {
		if filepath.Ext(file) != ".node" {
			continue
		}
		if name, _ := e.tracedPackage(file, defaults); name != "" {
			continue
		}
		if name, _ := owningPackage(file); name != "" {
			defaults = append(defaults, name)
		}
	}
	seen := map[string]bool{}
	kept := files[:0]
	for _, file := range files {
		name, root := e.tracedPackage(file, defaults)
		if name == "" {
			kept = append(kept, file)
			continue
		}
		if !seen[root] && !slices.Contains(macOSOnly, name) {
			if err := e.add(name, filepath.Join(root, "package.json")); err != nil {
				return nil, err
			}
			seen[root] = true
		}
	}
	return kept, nil
}

func owningPackage(file string) (name, root string) {
	path := filepath.ToSlash(file)
	i := strings.LastIndex(path, nodeModules)
	if i < 0 {
		return "", ""
	}
	start := i + len(nodeModules)
	name = packageName.FindString(path[start:])
	if name == "" {
		return "", ""
	}
	return name, path[:start+len(name)]
}

func (e externals) tracedPackage(file string, defaults []string) (name, root string) {
	path := filepath.ToSlash(file)
	for _, match := range installedPackage.FindAllStringIndex(path, -1) {
		name = path[match[0]+len(nodeModules) : match[1]]
		if e[name] != "" || slices.Contains(defaults, name) || slices.Contains(macOSOnly, name) {
			return name, path[:match[1]]
		}
	}
	return "", ""
}
