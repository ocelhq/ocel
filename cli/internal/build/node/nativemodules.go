package node

import (
	"debug/elf"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/clierror"
)

var (
	platformWords    = regexp.MustCompile(`[-_.](linux|linuxmusl|darwin|win32|windows|freebsd|android|x64|x86_64|ia32|arm64|aarch64|arm|armv7|gnu|gnueabihf|glibc|musl|msvc|universal)\b`)
	linuxArm64Glibc  = regexp.MustCompile(`linux[-_.](arm64|aarch64)([-_.](gnu|glibc))?$`)
	installedPackage = regexp.MustCompile(`^(.*/node_modules)/((?:@[^/]+/)?[^/]+)/`)
)

type nativePackage struct {
	name       string
	modulesDir string
	works      bool
}

func requireLinuxArm64(packageManager string, files []string) error {
	var packages []*nativePackage
	byPurpose := map[string]*nativePackage{}
	for _, file := range files {
		if filepath.Ext(file) != ".node" {
			continue
		}
		p := nativePackage{name: filepath.Base(file)}
		if match := installedPackage.FindStringSubmatch(filepath.ToSlash(file)); match != nil {
			p.modulesDir, p.name = match[1], match[2]
		}
		purpose := platformWords.ReplaceAllString(p.name, "")
		if byPurpose[purpose] == nil {
			byPurpose[purpose] = &p
			packages = append(packages, &p)
		}
		byPurpose[purpose].works = byPurpose[purpose].works || runsOnLinuxArm64(file)
	}

	packages = slices.DeleteFunc(packages, func(p *nativePackage) bool { return p.works })
	if len(packages) == 0 {
		return nil
	}

	var names []string
	prebuilt := map[string]bool{}
	for _, p := range packages {
		names = append(names, p.name)
		variants := linuxArm64Variants(p, files)
		if len(variants) == 0 {
			return incompatible(names).WithHint("%s was compiled on this machine; build on linux arm64, or use a version that ships prebuilt binaries", p.name)
		}
		for _, variant := range variants {
			prebuilt[variant] = true
		}
	}
	return incompatible(names).WithHint("%s", installHint(packageManager, slices.Sorted(maps.Keys(prebuilt))))
}

func incompatible(names []string) *clierror.Error {
	return clierror.New(clierror.NativeModuleIncompatible, "%s can't run on linux arm64, where the app runs", strings.Join(names, ", "))
}

func linuxArm64Variants(p *nativePackage, files []string) []string {
	for _, file := range files {
		if filepath.Base(file) != "package.json" {
			continue
		}
		var manifest struct {
			OptionalDependencies map[string]string `json:"optionalDependencies"`
		}
		raw, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(raw, &manifest) != nil || manifest.OptionalDependencies[p.name] == "" {
			continue
		}
		var variants []string
		for name, version := range manifest.OptionalDependencies {
			if linuxArm64Glibc.MatchString(name) {
				variants = append(variants, name+"@"+version)
			}
		}
		return variants
	}
	return nil
}

func installHint(packageManager string, packages []string) string {
	switch packageManager {
	case "pnpm":
		return "set supportedArchitectures in pnpm-workspace.yaml to os [current, linux], cpu [current, arm64] and libc [current, glibc], then run pnpm install"
	case "yarn":
		return "set supportedArchitectures in .yarnrc.yml to os [current, linux], cpu [current, arm64] and libc [current, glibc], then run yarn install"
	case "bun":
		return "run bun install --os=linux --cpu=arm64"
	default:
		return "run npm install --no-save --force " + strings.Join(packages, " ")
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
