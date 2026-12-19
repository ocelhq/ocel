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
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/dotocel"
	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

func install(ctx context.Context, in build.Input, versions map[string]string) error {
	if len(versions) == 0 {
		return nil
	}
	manifest, err := json.Marshal(map[string]any{"private": true, "dependencies": versions})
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
		if err := installPackages(ctx, dir, slices.Sorted(maps.Keys(versions))); err != nil {
			return err
		}
		current, err := installKey(ctx, dir, manifest, config)
		if err != nil {
			return err
		}
		if current != key {
			return failure.New(failure.BuildFailed, "npm registry settings changed during installation").WithHint("retry the build")
		}
		if err := os.Rename(filepath.Join(dir, "node_modules"), modules); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return os.CopyFS(filepath.Join(in.FunctionDir, "node_modules"), packageFiles{os.DirFS(modules)})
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
