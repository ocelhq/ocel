package compute

import (
	"archive/zip"
	"io"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/buildoutput/buildoutputtest"
	"github.com/ocelhq/ocel/pkg/provider"
)

func TestPackage_Zip(t *testing.T) {
	t.Run("holds the links of the function", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "function.zip")
		p := Package{
			Build:    provider.Build{Dir: buildoutputtest.Write(t, "")},
			Function: buildoutput.Function{Runtime: buildoutput.RuntimeNode24, Handler: "index.js", Links: map[string]string{"node_modules/greet": "../packages/greet"}},
		}
		if err := p.Zip(path, 1); err != nil {
			t.Fatal(err)
		}
		archive, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		for _, file := range archive.File {
			if file.Name != "node_modules/greet" {
				continue
			}
			content, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			target, _ := io.ReadAll(content)
			if file.Mode()&fs.ModeSymlink == 0 || string(target) != "../packages/greet" {
				t.Errorf("mode %v, target %q", file.Mode(), target)
			}
			return
		}
		t.Error("the link is missing")
	})
}
