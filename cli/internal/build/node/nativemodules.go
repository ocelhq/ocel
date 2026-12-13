package node

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

var (
	platformWords    = regexp.MustCompile(`[-_.](linux|linuxmusl|darwin|win32|windows|freebsd|android|x64|x86_64|ia32|arm64|aarch64|arm|armv7|gnu|gnueabihf|glibc|musl|msvc|universal)\b`)
	linuxArm64Glibc  = regexp.MustCompile(`linux[-_.](arm64|aarch64)([-_.](gnu|glibc))?$`)
	installedPackage = regexp.MustCompile(`^.*/node_modules/((?:@[^/]+/)?[^/]+)(?:/|$)`)
)

type nativePackage struct {
	name  string
	works bool
}

type prebuiltPackage struct {
	name     string
	version  string
	usedFrom string
}

func swapForLinuxArm64(files []string) (kept []string, missing []prebuiltPackage, err error) {
	kept = files
	for _, p := range nativePackagesThatCannotRun(files) {
		user, variants := prebuiltVariants(p.name, files)
		if len(variants) == 0 {
			return nil, nil, failure.New(failure.NativeModuleIncompatible, "%s can't run on linux arm64, where the app runs", p.name).
				WithHint("%s was compiled on this machine; build on linux arm64, or use a version that ships prebuilt binaries", p.name)
		}
		kept = slices.DeleteFunc(slices.Clone(kept), func(file string) bool {
			name := packageOf(file)
			return variants[name] != "" && platformWords.MatchString(name) && !linuxArm64Glibc.MatchString(name)
		})
		for _, name := range slices.Sorted(maps.Keys(variants)) {
			if linuxArm64Glibc.MatchString(name) {
				missing = append(missing, prebuiltPackage{name: name, version: variants[name], usedFrom: user})
			}
		}
	}
	return kept, missing, nil
}

func nativePackagesThatCannotRun(files []string) []*nativePackage {
	var packages []*nativePackage
	byPurpose := map[string]*nativePackage{}
	for _, file := range files {
		if filepath.Ext(file) != ".node" {
			continue
		}
		p := nativePackage{name: cmp.Or(packageOf(file), filepath.Base(file))}
		purpose := platformWords.ReplaceAllString(p.name, "")
		if byPurpose[purpose] == nil {
			byPurpose[purpose] = &p
			packages = append(packages, &p)
		}
		byPurpose[purpose].works = byPurpose[purpose].works || runsOnLinuxArm64(file)
	}
	return slices.DeleteFunc(packages, func(p *nativePackage) bool { return p.works })
}

func packageOf(file string) string {
	if match := installedPackage.FindStringSubmatch(filepath.ToSlash(file)); match != nil {
		return match[1]
	}
	return ""
}

func prebuiltVariants(name string, files []string) (usedFrom string, variants map[string]string) {
	for _, file := range files {
		if filepath.Base(file) != "package.json" {
			continue
		}
		var manifest struct {
			OptionalDependencies map[string]string `json:"optionalDependencies"`
		}
		if err := readJSON(file, &manifest); err != nil || manifest.OptionalDependencies[name] == "" {
			continue
		}
		if slices.ContainsFunc(slices.Collect(maps.Keys(manifest.OptionalDependencies)), linuxArm64Glibc.MatchString) {
			return filepath.Dir(file), manifest.OptionalDependencies
		}
	}
	return "", nil
}

func installPrebuilt(ctx context.Context, appDir, root, functionDir string, packages []prebuiltPackage) (err error) {
	if len(packages) == 0 {
		return nil
	}
	var specs []string
	for _, p := range packages {
		specs = append(specs, p.name+"@"+p.version)
	}
	ctx, end := progress.Start(ctx, "npm pack %s", strings.Join(specs, " "))
	defer end(&err)
	if err := requireInstalled("npm"); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "ocel-prebuilt-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	for i, p := range packages {
		var listed, log bytes.Buffer
		if err := process.Run(ctx, process.Command{
			Args:   []string{"npm", "pack", "--json", "--prefer-offline", "--pack-destination", dir, specs[i]},
			Dir:    appDir,
			Stdout: &listed,
			Stderr: &log,
		}); err != nil {
			return failure.New(failure.NativeModuleIncompatible, "can't download %s, which the app needs on linux arm64", specs[i]).
				WithHint(buildHint).WithOutput(log.String()).WithCause(err)
		}
		var packed []struct {
			Filename string `json:"filename"`
		}
		if err := json.Unmarshal(listed.Bytes(), &packed); err != nil || len(packed) != 1 {
			return fmt.Errorf("read what npm pack %s printed: %w", specs[i], errors.Join(err, errors.New(listed.String())))
		}
		to := filepath.Join(functionDir, relative(root, p.usedFrom), "node_modules", filepath.FromSlash(p.name))
		if err := extractPackage(filepath.Join(dir, filepath.Base(packed[0].Filename)), to); err != nil {
			return fmt.Errorf("unpack %s: %w", specs[i], err)
		}
	}
	return nil
}

func extractPackage(archive, to string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	entries := tar.NewReader(unzipped)
	for {
		entry, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		_, name, _ := strings.Cut(entry.Name, "/")
		if entry.Typeflag != tar.TypeReg {
			continue
		}
		if !filepath.IsLocal(name) {
			return fmt.Errorf("it holds a file outside itself: %s", entry.Name)
		}
		content, err := io.ReadAll(entries)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(to, name), content); err != nil {
			return err
		}
	}
}

func runsOnLinuxArm64(path string) bool {
	file, err := elf.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	if file.Machine != elf.EM_AARCH64 {
		return false
	}
	libraries, err := file.ImportedLibraries()
	return err == nil && !slices.ContainsFunc(libraries, func(name string) bool { return strings.Contains(name, "musl") })
}
