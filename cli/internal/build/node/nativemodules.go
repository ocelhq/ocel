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
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"deps.dev/util/semver"

	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

var (
	platformWords    = regexp.MustCompile(`[-_.](linux|linuxmusl|darwin|win32|windows|freebsd|android|x64|x86_64|ia32|arm64|aarch64|arm|armv7|gnu|gnueabihf|glibc|musl|msvc|universal)\b`)
	linuxArm64Glibc  = regexp.MustCompile(`linux[-_.](arm64|aarch64)([-_.](gnu|glibc))?$`)
	validPackageName = regexp.MustCompile(`^(@[a-zA-Z0-9][a-zA-Z0-9._-]*/)?[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	platformSuffix   = regexp.MustCompile(`^(linux|linuxmusl|darwin|win32|windows|freebsd|android)([-_.]|$)`)
	installedPackage = regexp.MustCompile(`^.*/node_modules/((?:@[^/]+/)?[^/]+)(?:/|$)`)
	nativeMagic      = [][]byte{[]byte("\x7fELF"), {0xfe, 0xed, 0xfa, 0xce}, {0xfe, 0xed, 0xfa, 0xcf}, {0xce, 0xfa, 0xed, 0xfe}, {0xcf, 0xfa, 0xed, 0xfe}, {0xca, 0xfe, 0xba, 0xbe}, []byte("MZ")}
	privateNames     = []string{".git", ".hg", ".svn", ".git-credentials", ".netrc", "_netrc", ".npmrc", ".pnpmrc", "bunfig.toml", ".bunfig.toml"}
)

type nativePackage struct {
	name  string
	works bool
}

type prebuiltPackage struct {
	name      string
	version   string
	usedFrom  string
	installed string
}

type tracedPackage struct {
	Name         string            `json:"name"`
	OS           []string          `json:"os"`
	Dependencies map[string]string `json:"dependencies"`
	Optional     map[string]string `json:"optionalDependencies"`
	Peers        map[string]string `json:"peerDependencies"`
	PeersMeta    map[string]struct {
		Optional bool `json:"optional"`
	} `json:"peerDependenciesMeta"`

	dir        string
	files      []string
	loaded     bool
	foreign    bool
	dropped    bool
	declarers  []*tracedPackage
	neededBy   []*tracedPackage
	replacedBy []*tracedPackage
}

func (p *tracedPackage) absorb(other *tracedPackage) {
	p.Name = cmp.Or(p.Name, other.Name)
	if p.OS == nil {
		p.OS = other.OS
	}
	if p.Dependencies == nil {
		p.Dependencies = other.Dependencies
	}
	if p.Optional == nil {
		p.Optional = other.Optional
	}
	if p.Peers == nil {
		p.Peers, p.PeersMeta = other.Peers, other.PeersMeta
	}
	p.files = append(p.files, other.files...)
	p.loaded = p.loaded || other.loaded
}

func (p *tracedPackage) ownsFamily(family string) bool {
	owner := path.Base(cmp.Or(p.Name, filepath.ToSlash(filepath.Base(p.dir))))
	return family == "@"+owner+"/" || strings.HasPrefix(path.Base(family), owner+"-")
}

type tracedPackages struct {
	byDir  map[string]*tracedPackage
	byReal map[string]*tracedPackage
}

func indexPackages(files []string) *tracedPackages {
	packages := &tracedPackages{byDir: map[string]*tracedPackage{}, byReal: map[string]*tracedPackage{}}
	var links, workspaceFiles []string
	for _, file := range files {
		dir := packageDir(file)
		manifest := filepath.Base(file) == "package.json"
		if manifest {
			dir = filepath.Dir(file)
		}
		if dir == "" {
			workspaceFiles = append(workspaceFiles, file)
			continue
		}
		if file == dir {
			links = append(links, file)
			continue
		}
		p := packages.byDir[dir]
		if p == nil {
			p = &tracedPackage{dir: dir}
			packages.byDir[dir] = p
		}
		if manifest {
			_ = readJSON(file, p)
			continue
		}
		p.loaded = true
		p.files = append(p.files, file)
	}
	for _, file := range workspaceFiles {
		for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
			if p := packages.byDir[dir]; p != nil {
				p.loaded = true
				p.files = append(p.files, file)
				break
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	packages.followLinks(links)
	owners := packages.owners()
	for _, dir := range owners {
		p := packages.byDir[dir]
		p.foreign = !supportsLinux(p.OS)
		for name := range p.Dependencies {
			if dep := packages.resolve(dir, name); dep != nil {
				dep.declarers = append(dep.declarers, p)
				if _, optional := p.Optional[name]; !optional {
					dep.neededBy = append(dep.neededBy, p)
				}
			}
		}
		for name := range p.Peers {
			if dep := packages.resolve(dir, name); dep != nil {
				dep.declarers = append(dep.declarers, p)
				if !p.PeersMeta[name].Optional {
					dep.neededBy = append(dep.neededBy, p)
				}
			}
		}
		for name := range p.Optional {
			if dep := packages.resolve(dir, name); dep != nil {
				dep.declarers = append(dep.declarers, p)
			}
		}
	}
	packages.markDropped(owners)
	for _, dir := range owners {
		if packages.drops(dir) {
			continue
		}
		owner := packages.byDir[dir]
		for name := range owner.Optional {
			if !linuxArm64Glibc.MatchString(name) {
				continue
			}
			for _, host := range packages.hostVariants(dir, name) {
				if validPackageName.MatchString(name) || packages.bundlesBinary(dir, name) {
					host.replacedBy = append(host.replacedBy, owner)
				} else if owner.loaded {
					host.neededBy = append(host.neededBy, owner)
				}
			}
		}
	}
	for _, p := range packages.byDir {
		p.dropped = false
	}
	packages.markDropped(owners)
	return packages
}

func (packages *tracedPackages) followLinks(links []string) {
	var real, linked []string
	for _, dir := range slices.Sorted(maps.Keys(packages.byDir)) {
		if info, err := os.Lstat(dir); err == nil && isLink(info) {
			linked = append(linked, dir)
		} else {
			real = append(real, dir)
		}
	}
	for _, dir := range append(real, linked...) {
		target, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		if p := packages.byReal[target]; p != nil {
			p.absorb(packages.byDir[dir])
			packages.byDir[dir] = p
		} else {
			packages.byReal[target] = packages.byDir[dir]
		}
	}
	for _, link := range links {
		if target, err := filepath.EvalSymlinks(link); err == nil && packages.byReal[target] != nil {
			packages.byDir[link] = packages.byReal[target]
		}
	}
}

func (packages *tracedPackages) owners() []string {
	var owners []string
	for dir, p := range packages.byDir {
		if dir == p.dir {
			owners = append(owners, dir)
		}
	}
	slices.Sort(owners)
	return owners
}

func (packages *tracedPackages) markDropped(owners []string) {
	for changed := true; changed; {
		changed = false
		for _, dir := range owners {
			if p := packages.byDir[dir]; !p.dropped && packages.unused(p) {
				p.dropped = true
				changed = true
			}
		}
	}
}

func (packages *tracedPackages) unused(p *tracedPackage) bool {
	kept := func(other *tracedPackage) bool { return !packages.drops(other.dir) }
	if len(p.replacedBy) > 0 && (!slices.ContainsFunc(p.neededBy, kept) || slices.ContainsFunc(p.files, isNative)) {
		return true
	}
	if len(p.declarers) == 0 {
		return false
	}
	return !slices.ContainsFunc(p.declarers, kept) || p.foreign && !slices.ContainsFunc(p.neededBy, kept)
}

func (packages *tracedPackages) drops(file string) bool {
	for dir := file; ; dir = filepath.Dir(dir) {
		if p := packages.byDir[dir]; p != nil && p.dropped {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

func isNative(file string) bool {
	if filepath.Ext(file) == ".node" {
		return true
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		return false
	}
	return slices.ContainsFunc(nativeMagic, func(m []byte) bool { return bytes.HasPrefix(magic, m) })
}

func swapForLinuxArm64(ctx context.Context, files []string) (kept []string, missing []prebuiltPackage, err error) {
	packages := indexPackages(files)
	staged := map[string]bool{}
	for _, dir := range packages.owners() {
		if packages.drops(dir) {
			continue
		}
		owner := packages.byDir[dir]
		for _, name := range slices.Sorted(maps.Keys(owner.Optional)) {
			if packages.needsPrebuilt(dir, name) {
				version := owner.Optional[name]
				installed := installedForLinuxArm64(dir, name, version)
				if installed == "" && strings.HasPrefix(version, "workspace:") {
					return nil, nil, failure.New(failure.NativeModuleIncompatible, "can't find a compatible linux arm64 binary for %s@%s", name, version).
						WithHint("install and build %s in the workspace for linux arm64", name)
				}
				missing = append(missing, prebuiltPackage{name: name, version: version, usedFrom: dir, installed: installed})
				staged[filepath.Join(dir, "node_modules", filepath.FromSlash(name))] = true
			}
		}
	}
	for _, file := range files {
		if staged[packageDir(file)] {
			continue
		}
		if packages.drops(file) {
			if filepath.Base(file) == "package.json" {
				name := cmp.Or(packageOf(file), filepath.Base(filepath.Dir(file)))
				progress.Note(ctx, "skipping %s: linux arm64 doesn't use it", name)
			}
			continue
		}
		kept = append(kept, file)
	}
	if incompatible := nativePackagesThatCannotRun(kept); len(incompatible) > 0 {
		p := incompatible[0]
		return nil, nil, failure.New(failure.NativeModuleIncompatible, "%s can't run on linux arm64, where the app runs", p.name).
			WithHint("%s was compiled on this machine; build on linux arm64, or use a version that ships prebuilt binaries", p.name)
	}
	return kept, missing, nil
}

func (packages *tracedPackages) needsPrebuilt(dir, name string) bool {
	if !linuxArm64Glibc.MatchString(name) || !validPackageName.MatchString(name) {
		return false
	}
	family := linuxArm64Glibc.ReplaceAllString(name, "")
	owner := packages.byDir[dir]
	needed := owner.loaded && owner.ownsFamily(family) || len(packages.hostVariants(dir, name)) > 0
	return needed && !packages.bundlesBinary(dir, name)
}

func (packages *tracedPackages) bundlesBinary(dir, name string) bool {
	target, lookup := packages.find(dir, name)
	if lookup == "" || packages.drops(lookup) || packages.drops(target.dir) {
		return false
	}
	return matchesPackage(target.dir, name, packages.byDir[dir].Optional[name]) && slices.ContainsFunc(target.files, runsOnLinuxArm64)
}

func (packages *tracedPackages) hostVariants(dir, name string) []*tracedPackage {
	family := linuxArm64Glibc.ReplaceAllString(name, "")
	var hosts []*tracedPackage
	for sibling := range packages.byDir[dir].Optional {
		suffix, ok := strings.CutPrefix(sibling, family)
		if !ok || linuxArm64Glibc.MatchString(sibling) || !platformSuffix.MatchString(suffix) {
			continue
		}
		if host := packages.resolve(dir, sibling); host != nil {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func (packages *tracedPackages) resolve(dir, name string) *tracedPackage {
	p, _ := packages.find(dir, name)
	return p
}

func (packages *tracedPackages) find(dir, name string) (p *tracedPackage, tracedDir string) {
	for ; ; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, "node_modules", filepath.FromSlash(name))
		if p := packages.byDir[candidate]; p != nil {
			return p, candidate
		}
		if real, err := filepath.EvalSymlinks(candidate); err == nil {
			return packages.byReal[real], ""
		}
		if filepath.Dir(dir) == dir {
			return nil, ""
		}
	}
}

func locate(dir, name string) string {
	for ; ; dir = filepath.Dir(dir) {
		if real, err := filepath.EvalSymlinks(filepath.Join(dir, "node_modules", filepath.FromSlash(name))); err == nil {
			return real
		}
		if filepath.Dir(dir) == dir {
			return ""
		}
	}
}

func matchesPackage(dir, name, version string) bool {
	var manifest struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if readJSON(filepath.Join(dir, "package.json"), &manifest) != nil || manifest.Name != name {
		return false
	}
	if spec, workspace := strings.CutPrefix(version, "workspace:"); workspace {
		switch spec {
		case "*", "^", "~":
			installed, err := semver.NPM.Parse(manifest.Version)
			return err == nil && !installed.IsWildcard()
		case "":
			return false
		}
		version = spec
	}
	constraint, err := semver.NPM.ParseConstraint(version)
	return err == nil && constraint.Match(manifest.Version)
}

func installedForLinuxArm64(dir, name, version string) string {
	installed := locate(dir, name)
	if installed == "" || !matchesPackage(installed, name, version) {
		return ""
	}
	var binary bool
	err := walkPackage(installed, func(_, source string) error {
		binary = binary || runsOnLinuxArm64(source)
		return nil
	})
	if err != nil || !binary {
		return ""
	}
	return installed
}

func walkPackage(dir string, visit func(path, source string) error) error {
	return filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		if isPrivate(entry.Name()) || entry.IsDir() && entry.Name() == "node_modules" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			return visit(path, path)
		}
		if entry.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		target, err := filepath.EvalSymlinks(path)
		rel := relative(dir, target)
		if err != nil || rel == "" {
			return fmt.Errorf("%s links outside its package", path)
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if slices.ContainsFunc(parts, isEnvFile) {
			return nil
		}
		if slices.ContainsFunc(parts, isPrivate) || slices.Contains(parts, "node_modules") {
			return fmt.Errorf("%s links to an excluded file", path)
		}
		if info, err := os.Stat(target); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%s doesn't link to a file", path)
		}
		return visit(path, target)
	})
}

func packageDir(file string) string {
	path := filepath.ToSlash(file)
	if match := installedPackage.FindStringSubmatchIndex(path); match != nil {
		return filepath.FromSlash(path[:match[3]])
	}
	return ""
}

func supportsLinux(platforms []string) bool {
	allowed := true
	for _, platform := range platforms {
		if platform == "!linux" {
			return false
		}
		if !strings.HasPrefix(platform, "!") {
			allowed = false
		}
	}
	return allowed || slices.Contains(platforms, "linux") || slices.Contains(platforms, "any")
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

func installPrebuilt(ctx context.Context, appDir, root, functionDir string, packages []prebuiltPackage) error {
	var downloads []prebuiltPackage
	for _, p := range packages {
		if p.installed == "" {
			downloads = append(downloads, p)
			continue
		}
		if err := copyPackage(p.installed, prebuiltDir(root, functionDir, p)); err != nil {
			return fmt.Errorf("copy %s: %w", p.name, err)
		}
	}
	return downloadPrebuilt(ctx, appDir, root, functionDir, downloads)
}

func prebuiltDir(root, functionDir string, p prebuiltPackage) string {
	return filepath.Join(functionDir, relative(root, p.usedFrom), "node_modules", filepath.FromSlash(p.name))
}

func copyPackage(from, to string) error {
	return walkPackage(from, func(path, source string) error {
		return copyFile(source, filepath.Join(to, relative(from, path)))
	})
}

func isPrivate(name string) bool {
	name = strings.ToLower(name)
	return slices.Contains(privateNames, name) || strings.HasPrefix(name, ".yarnrc") || isEnvFile(name)
}

func isEnvFile(name string) bool {
	name = strings.ToLower(name)
	return name == ".env" || strings.HasPrefix(name, ".env.")
}

func downloadPrebuilt(ctx context.Context, appDir, root, functionDir string, packages []prebuiltPackage) (err error) {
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
		if err := extractPackage(filepath.Join(dir, filepath.Base(packed[0].Filename)), prebuiltDir(root, functionDir, p)); err != nil {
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
		if slices.ContainsFunc(strings.Split(name, "/"), isPrivate) {
			continue
		}
		content, err := io.ReadAll(entries)
		if err != nil {
			return err
		}
		path := filepath.Join(to, name)
		if err := writeFile(path, content); err != nil {
			return err
		}
		if entry.Mode&0o111 != 0 {
			if err := os.Chmod(path, 0o755); err != nil {
				return err
			}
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
