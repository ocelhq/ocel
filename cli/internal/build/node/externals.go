package node

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/dotocel"
	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

var (
	packageName     = regexp.MustCompile(`^(?:@[\w.-]+/)?[\w-][\w.-]*`)
	versionNumber   = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[\w.-]+)?(?:\+[\w.-]+)?$`)
	platformPackage = regexp.MustCompile(`^(?:@img/sharp-|@libsql/(?:darwin|linux|win32)-|@next/safe-image-optimization-|@node-rs/(?:argon2|bcrypt)-)`)
)

type externals struct {
	names    map[string]bool
	versions map[string]string
}

func runtimePackages(dir source.Dir) (*externals, error) {
	if _, required := dir.Package.Dependencies["fsevents"]; required {
		return nil, failure.New(failure.NativeModuleIncompatible, "fsevents only runs on macOS").WithHint("make it optional and skip it on Linux")
	}
	e := &externals{names: map[string]bool{}, versions: map[string]string{}}
	for _, name := range []string{
		"@next/safe-image-optimization", "@node-rs/argon2", "@node-rs/bcrypt",
		"argon2", "bcrypt", "bufferutil", "libsql", "pino", "pino-pretty", "sharp", "sodium-native", "utf-8-validate",
	} {
		e.names[name] = true
	}
	for _, name := range dir.Package.Ocel.External {
		if name == "" || packageName.FindString(name) != name || name == "fsevents" {
			return nil, failure.New(failure.InvalidConfig, "invalid external package %q", name).WithHint("use package names in package.json's ocel.external")
		}
		e.names[name] = true
		if err := e.add(name, dir.Path); err != nil {
			return nil, err
		}
	}
	return e, nil
}

func (e *externals) add(name, from string) error {
	path := filepath.Join("node_modules", filepath.FromSlash(name), "package.json")
	dir, ok := findUp(from, path)
	if !ok {
		return failure.New(failure.DependenciesMissing, "can't find external package %s", name).WithHint("install it in the app first")
	}
	manifest, err := filepath.EvalSymlinks(filepath.Join(dir, path))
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
	if old := e.versions[name]; old != "" && old != p.Version {
		return failure.New(failure.NativeModuleIncompatible, "%s needs two versions, %s and %s", name, old, p.Version).WithHint("use the same external package version throughout the app")
	}
	e.versions[name] = p.Version
	return nil
}

func (e *externals) prepare(ctx context.Context, in build.Input, files []string) ([]string, error) {
	seen := map[string]bool{}
	kept := files[:0]
	for _, file := range files {
		path := filepath.ToSlash(file)
		if i := strings.LastIndex(path, "/node_modules/"); i >= 0 {
			parent := path[:i]
			name := packageName.FindString(path[i+len("/node_modules/"):])
			if e.names[name] {
				key := parent + "/" + name
				if !seen[key] {
					if err := e.add(name, filepath.FromSlash(parent)); err != nil {
						return nil, err
					}
					seen[key] = true
				}
				continue
			}
			if name == "fsevents" || platformPackage.MatchString(name) {
				continue
			}
		}
		if filepath.Ext(file) == ".node" {
			return nil, failure.New(failure.NativeModuleIncompatible, "can't package %s for linux arm64", filepath.Base(file)).WithHint("add the package that loads it to ocel.external in package.json")
		}
		kept = append(kept, file)
	}
	if len(e.versions) > 0 {
		if err := e.install(ctx, in); err != nil {
			return nil, err
		}
	}
	return kept, nil
}

func (e *externals) install(ctx context.Context, in build.Input) error {
	manifest, err := json.Marshal(map[string]any{"private": true, "dependencies": e.versions})
	if err != nil {
		return err
	}
	key := sha256.New()
	key.Write(manifest)
	key.Write([]byte(os.Getenv("npm_config_registry")))
	var config string
	if root, ok := findUp(in.AppDir, ".npmrc"); ok {
		config = filepath.Join(root, ".npmrc")
		settings, err := os.ReadFile(config)
		if err != nil {
			return err
		}
		key.Write(settings)
	}
	cache := filepath.Join(dotocel.Path(in.AppDir), "cache", "linux-arm64", fmt.Sprintf("%x", key.Sum(nil)))
	modules := filepath.Join(cache, "node_modules")
	if _, err := os.Stat(modules); errors.Is(err, fs.ErrNotExist) {
		if err := installPackages(ctx, config, cache, manifest, slices.Sorted(maps.Keys(e.versions))); err != nil {
			return err
		}
	}
	return os.CopyFS(filepath.Join(in.FunctionDir, "node_modules"), os.DirFS(modules))
}

func installPackages(ctx context.Context, config, cache string, manifest []byte, names []string) (err error) {
	ctx, end := progress.Start(ctx, "installing %s for linux arm64", strings.Join(names, ", "))
	defer end(&err)
	if err := requireInstalled("npm"); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(cache), "install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := writeFile(filepath.Join(dir, "package.json"), manifest); err != nil {
		return err
	}
	args := []string{
		"npm", "install", "--prefix", dir, "--workspaces=false",
		"--os=linux", "--cpu=arm64", "--libc=glibc", "--include=optional", "--omit=dev",
		"--ignore-scripts", "--install-strategy=shallow", "--no-bin-links", "--no-package-lock",
		"--no-audit", "--no-fund", "--prefer-offline",
	}
	if config != "" {
		args = append(args, "--userconfig", config)
	}
	var log bytes.Buffer
	if err := process.Run(ctx, process.Command{Args: args, Dir: dir, Stdout: &log, Stderr: &log}); err != nil {
		return failure.New(failure.NativeModuleIncompatible, "can't install %s for linux arm64", strings.Join(names, ", ")).WithHint("check the npm registry and package versions").WithOutput(log.String()).WithCause(err)
	}
	if err := os.Remove(filepath.Join(dir, "node_modules", ".package-lock.json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(dir, cache)
}
