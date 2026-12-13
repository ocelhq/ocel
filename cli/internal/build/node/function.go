package node

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ocelhq/ocel/pkg/buildoutput"
)

func writeFunction(root, appDir, functionDir string, p program, files []string) (buildoutput.Function, error) {
	for _, file := range files {
		if p.compiled != nil && file == p.file {
			continue
		}
		if err := copyFile(file, filepath.Join(functionDir, relative(root, file)), root); err != nil {
			return buildoutput.Function{}, fmt.Errorf("copy %s: %w", file, err)
		}
	}
	if p.compiled != nil {
		if err := writeCompiled(filepath.Join(functionDir, relative(root, p.file)), p.compiled); err != nil {
			return buildoutput.Function{}, err
		}
	}
	return buildoutput.Function{
		Runtime:          buildoutput.RuntimeNode24,
		Handler:          filepath.ToSlash(relative(root, p.file)),
		LauncherType:     "Nodejs",
		WorkingDirectory: filepath.ToSlash(relative(root, appDir)),
	}, nil
}

func relative(dir, path string) string {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return rel
}

func writeCompiled(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o644)
}

func copyFile(from, to, root string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return copyLink(from, to, root)
	case info.IsDir():
		return os.MkdirAll(to, 0o755)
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

func copyLink(from, to, root string) error {
	target, err := os.Readlink(from)
	if err != nil {
		return err
	}
	if filepath.IsAbs(target) {
		if relative(root, target) == "" {
			return fmt.Errorf("it links to %s, outside %s", target, root)
		}
		if target, err = filepath.Rel(filepath.Dir(from), target); err != nil {
			return err
		}
	}
	return os.Symlink(target, to)
}
