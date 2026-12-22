package node

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
)

func writeFunction(root, appDir, functionDir string, p program, files []string) (buildoutput.Output, error) {
	if p.compiled != nil {
		files = slices.DeleteFunc(files, func(file string) bool { return file == p.file })
	}
	links, err := copyFiles(files, root, functionDir, nil)
	if err != nil {
		return buildoutput.Output{}, err
	}
	if p.compiled != nil {
		if err := writeFile(filepath.Join(functionDir, relative(root, p.file)), p.compiled); err != nil {
			return buildoutput.Output{}, err
		}
	}
	function := nodeFunction(relative(root, p.file), relative(root, appDir))
	function.Links = links
	return buildoutput.Output{Function: function}, nil
}

func nodeFunction(handler, workingDirectory string) buildoutput.Function {
	return buildoutput.Function{
		Runtime:          buildoutput.RuntimeNode24,
		Handler:          filepath.ToSlash(handler),
		LauncherType:     "Nodejs",
		WorkingDirectory: filepath.ToSlash(workingDirectory),
	}
}

func copyFiles(files []string, root, to string, external externals) (links map[string]string, err error) {
	links = map[string]string{}
	for _, file := range files {
		if filepath.Ext(file) == ".node" {
			return nil, failure.New(failure.NativeModuleIncompatible, "can't package %s for linux arm64", filepath.Base(file)).WithHint("add the package that loads it to ocel.external in package.json")
		}
		info, err := os.Lstat(file)
		if err != nil {
			return nil, err
		}
		name := relative(root, file)
		if isLink(info) {
			target, err := readLink(file, root, external)
			if err != nil {
				return nil, fmt.Errorf("copy %s: %w", file, err)
			}
			links[filepath.ToSlash(name)] = filepath.ToSlash(target)
			continue
		}
		if err := copyFile(file, filepath.Join(to, name)); err != nil {
			return nil, fmt.Errorf("copy %s: %w", file, err)
		}
	}
	return links, nil
}

func isLink(info fs.FileInfo) bool {
	const windowsJunction = fs.ModeIrregular
	return info.Mode()&(fs.ModeSymlink|windowsJunction) != 0
}

func relative(dir, path string) string {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return rel
}

func writeFile(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o644)
}

func copyFile(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return os.MkdirAll(to, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	return errors.Join(err, target.Close())
}

func readLink(link, root string, external externals) (target string, err error) {
	target, err = os.Readlink(link)
	if err != nil {
		return "", err
	}
	dest := filepath.Clean(target)
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(link), target)
	}
	if name, pkg := owningPackage(dest); external[name] != "" && pkg == filepath.ToSlash(dest) {
		return filepath.Rel(filepath.Dir(link), filepath.Join(root, "node_modules", name))
	}
	if !filepath.IsAbs(target) {
		return target, nil
	}
	if relative(root, target) == "" {
		return "", fmt.Errorf("it links to %s, outside %s", target, root)
	}
	return filepath.Rel(filepath.Dir(link), target)
}
