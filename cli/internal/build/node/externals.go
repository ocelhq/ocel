package node

import (
	"encoding/json"
	"errors"
	"io/fs"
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

type packageManifest struct {
	Name, Main, Version  string
	OS, CPU, Libc        platformList
	OptionalDependencies map[string]string
}

func (p packageManifest) compatible() bool {
	return p.OS.allows("linux") && p.CPU.allows("arm64") && p.Libc.allows("glibc")
}

func tracedPackages(files []string) (map[string]packageManifest, error) {
	packages := map[string]packageManifest{}
	for _, file := range files {
		_, root := owningPackage(file)
		if _, seen := packages[root]; root == "" || seen {
			continue
		}
		var pkg packageManifest
		if err := readJSON(filepath.Join(root, "package.json"), &pkg); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		packages[root] = pkg
	}
	return packages, nil
}

func (e externals) filterTrace(files, defaults []string, packages map[string]packageManifest) ([]string, error) {
	bindings := map[string]string{}
	for _, file := range files {
		if filepath.Ext(file) != ".node" {
			continue
		}
		if name, _ := e.tracedPackage(file, defaults); name != "" {
			continue
		}
		if name, root := owningPackage(file); name != "" {
			bindings[name] = root
		}
	}
	if len(bindings) > 0 && packages == nil {
		var err error
		packages, err = tracedPackages(files)
		if err != nil {
			return nil, err
		}
	}
	defaults = slices.Clip(defaults)
	replaced := map[string]bool{}
	for root, pkg := range packages {
		loader, _ := owningPackage(root)
		if loader != pkg.Name || !pkg.compatible() {
			continue
		}
		for dep := range pkg.OptionalDependencies {
			if binding := bindings[dep]; binding != "" && !packages[binding].compatible() {
				defaults = append(defaults, loader)
				replaced[dep] = true
			}
		}
	}
	for name, root := range bindings {
		if replaced[name] {
			continue
		}
		if !packages[root].compatible() {
			return nil, failure.New(failure.NativeModuleIncompatible, "can't package %s for linux arm64", name).WithHint("add the package that loads it to ocel.external in package.json")
		}
		defaults = append(defaults, name)
	}
	seen := map[string]bool{}
	kept := files[:0]
	for _, file := range files {
		if name, _ := owningPackage(file); replaced[name] {
			continue
		}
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

type platformList []string

func (p *platformList) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*p = platformList{value}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(p))
}

func (p platformList) allows(target string) bool {
	if len(p) == 1 && p[0] == "any" {
		return true
	}
	restricted, matched := false, false
	for _, value := range p {
		if value == "!"+target {
			return false
		}
		if !strings.HasPrefix(value, "!") {
			restricted = true
			matched = matched || value == target
		}
	}
	return !restricted || matched
}
