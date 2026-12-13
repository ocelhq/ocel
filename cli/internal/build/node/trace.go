package node

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/process"
)

//go:generate npm --prefix trace ci --no-audit --no-fund
//go:generate npm --prefix trace run build

//go:embed all:trace/dist
var tracer embed.FS

func trace(ctx context.Context, root, appDir string, p program) ([]string, error) {
	script, err := tracer.ReadFile("trace/dist/trace.mjs")
	if err != nil {
		return nil, errors.New("this ocel was built without its tracer; run go generate ./... and build it again")
	}
	if _, err := exec.LookPath("node"); err != nil {
		return nil, clierror.New(clierror.NodeMissing, "node is not installed").WithHint("install Node.js 24 from https://nodejs.org")
	}

	dir, err := os.MkdirTemp("", "ocel-trace-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "trace.mjs")
	if err := os.WriteFile(path, script, 0o600); err != nil {
		return nil, err
	}

	input, err := json.Marshal(struct {
		Base     string `json:"base"`
		AppDir   string `json:"appDir"`
		File     string `json:"file"`
		Compiled []byte `json:"compiled,omitempty"`
	}{root, appDir, p.file, p.compiled})
	if err != nil {
		return nil, err
	}

	var output, log bytes.Buffer
	cmd := exec.Command("node", path)
	cmd.Dir = appDir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), &output, &log
	if err := process.Run(ctx, cmd); err != nil {
		return nil, clierror.New(clierror.BuildFailed, "can't find the files %s uses\n%s", p.file, log.String()).WithCause(err)
	}

	var files []string
	return files, json.Unmarshal(output.Bytes(), &files)
}
