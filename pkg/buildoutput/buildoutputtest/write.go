package buildoutputtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ocelhq/ocel/pkg/buildoutput"
)

func Write(t *testing.T, handler string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	err := buildoutput.Write(dir, buildoutput.Output{Function: buildoutput.Function{Runtime: buildoutput.RuntimeNode24, Handler: "index.js", LauncherType: "Nodejs", WorkingDirectory: "."}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(buildoutput.FunctionDir(dir), "index.js"), []byte(handler), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}
