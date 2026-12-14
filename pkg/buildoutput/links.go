package buildoutput

import (
	"os"
	"path/filepath"
)

func (f Function) CreateLinks(dir string) error {
	for link, target := range f.Links {
		path := filepath.Join(dir, filepath.FromSlash(link))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(filepath.FromSlash(target), path); err != nil {
			return err
		}
	}
	return nil
}
