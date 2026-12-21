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
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

var targetBinding = regexp.MustCompile(`(?:^|[-/])linux-arm64(?:-gnu|-glibc)?$`)

func install(ctx context.Context, in build.Input, versions map[string]string) error {
	if len(versions) == 0 {
		return nil
	}
	required, bindings := map[string]string{}, map[string]string{}
	for name, version := range versions {
		if targetBinding.MatchString(name) {
			bindings[name] = version
		} else {
			required[name] = version
		}
	}
	manifest, err := json.Marshal(map[string]any{"private": true, "dependencies": required, "optionalDependencies": bindings})
	if err != nil {
		return err
	}
	if err := requireInstalled("npm"); err != nil {
		return err
	}
	root := filepath.Join(dotocel.Path(in.AppDir), "cache", "linux-arm64")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, "install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := writeFile(filepath.Join(dir, "package.json"), manifest); err != nil {
		return err
	}
	var config []byte
	if project, ok := findUp(in.AppDir, ".npmrc"); ok {
		config, err = os.ReadFile(filepath.Join(project, ".npmrc"))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, ".npmrc"), config, 0o600); err != nil {
			return err
		}
	}
	key, err := installKey(ctx, dir, manifest, config)
	if err != nil {
		return err
	}
	modules := filepath.Join(root, key)
	if _, err := os.Stat(modules); errors.Is(err, fs.ErrNotExist) {
		names := slices.Sorted(maps.Keys(versions))
		if err := installPackages(ctx, dir, names); err != nil {
			return err
		}
		staged := filepath.Join(dir, "node_modules")
		if err := validateInstall(staged, names); err != nil {
			return err
		}
		current, err := installKey(ctx, dir, manifest, config)
		if err != nil {
			return err
		}
		if current != key {
			return failure.New(failure.BuildFailed, "npm registry settings changed during installation").WithHint("retry the build")
		}
		if err := os.Rename(staged, modules); err != nil {
			if winner, statErr := os.Stat(modules); statErr != nil || !winner.IsDir() {
				return err
			}
		}
	} else if err != nil {
		return err
	}
	return os.CopyFS(filepath.Join(in.FunctionDir, "node_modules"), packageFiles{os.DirFS(modules)})
}

func validateInstall(modules string, names []string) error {
	for _, name := range names {
		root := filepath.Join(modules, name)
		pkg, err := validatePackage(root, name)
		if errors.Is(err, fs.ErrNotExist) {
			return failure.New(failure.NativeModuleIncompatible, "npm didn't install %s for linux arm64", name).WithHint("check the npm registry and package versions").WithCause(err)
		}
		if err != nil {
			return err
		}
		for dep := range pkg.OptionalDependencies {
			if !targetBinding.MatchString(dep) || packageName.FindString(dep) != dep {
				continue
			}
			_, err := validatePackage(filepath.Join(root, "node_modules", dep), dep)
			if errors.Is(err, fs.ErrNotExist) && slices.Contains(names, dep) {
				continue
			}
			if errors.Is(err, fs.ErrNotExist) {
				return failure.New(failure.NativeModuleIncompatible, "npm didn't install %s for %s", dep, name).WithHint("check that the npm registry serves the linux arm64 package and retry the build").WithCause(err)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func validatePackage(root, name string) (packageManifest, error) {
	var pkg packageManifest
	if err := readJSON(filepath.Join(root, "package.json"), &pkg); err != nil {
		return pkg, err
	}
	if !pkg.compatible() {
		return pkg, failure.New(failure.NativeModuleIncompatible, "%s doesn't support linux arm64", name).WithHint("add the package that loads it to ocel.external in package.json")
	}
	if filepath.Ext(pkg.Main) == ".node" {
		info, err := os.Stat(filepath.Join(root, pkg.Main))
		if err != nil || !info.Mode().IsRegular() {
			return pkg, failure.New(failure.NativeModuleIncompatible, "%s is missing %s", name, pkg.Main).WithHint("use a prebuilt binary for linux arm64 because Ocel skips npm install scripts")
		}
	}
	return pkg, nil
}

type packageFiles struct{ fs.FS }

func (files packageFiles) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(files.FS, name)
	return slices.DeleteFunc(entries, func(entry fs.DirEntry) bool {
		return entry.Name() == ".package-lock.json" || privateName.MatchString(strings.ToLower(entry.Name()))
	}), err
}

func installKey(ctx context.Context, dir string, manifest, config []byte) (string, error) {
	var out bytes.Buffer
	args := []string{"npm", "config", "list", "--json", "--prefix", dir, "--workspaces=false"}
	if err := process.Run(ctx, process.Command{Args: args, Dir: dir, Stdout: &out}); err != nil {
		return "", failure.New(failure.BuildFailed, "can't read npm registry settings").WithHint("check your npm configuration").WithCause(err)
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(out.Bytes(), &settings); err != nil {
		return "", err
	}
	maps.DeleteFunc(settings, func(key string, _ json.RawMessage) bool {
		return key != "registry" && key != "replace-registry-host" && !strings.HasSuffix(key, ":registry")
	})
	key := sha256.New()
	key.Write(manifest)
	key.Write(config)
	if err := json.NewEncoder(key).Encode(settings); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", key.Sum(nil)), nil
}

func installPackages(ctx context.Context, dir string, names []string) (err error) {
	ctx, end := progress.Start(ctx, "installing %s for linux arm64", strings.Join(names, ", "))
	defer end(&err)
	args := []string{
		"npm", "install", "--prefix", dir, "--workspaces=false",
		"--os=linux", "--cpu=arm64", "--libc=glibc", "--include=optional", "--omit=dev",
		"--ignore-scripts", "--install-strategy=shallow", "--no-bin-links", "--no-package-lock",
		"--no-audit", "--no-fund", "--prefer-offline",
	}
	var log bytes.Buffer
	if err := process.Run(ctx, process.Command{Args: args, Dir: dir, Stdout: &log, Stderr: &log}); err != nil {
		return failure.New(failure.NativeModuleIncompatible, "can't install %s for linux arm64", strings.Join(names, ", ")).WithHint("check the npm registry and package versions").WithOutput(log.String()).WithCause(err)
	}
	return nil
}
