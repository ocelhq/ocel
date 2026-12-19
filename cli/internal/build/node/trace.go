package node

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ocelhq/ocel/cli/internal/dotocel"
	"github.com/ocelhq/ocel/cli/internal/process"
	nodetracer "github.com/ocelhq/ocel/packages/node-tracer"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

var privateName = regexp.MustCompile(`^(?:\.git|\.hg|\.svn|\.git-credentials|\.netrc|_netrc|\.npmrc|\.pnpmrc|\.?bunfig\.toml|\.yarnrc.*|\.env(?:\..*)?)$`)

func trace(ctx context.Context, root, appDir string, p program) (files []string, err error) {
	ctx, end := progress.Start(ctx, "tracing files")
	defer end(&err)
	script, err := nodetracer.Script()
	if err != nil {
		return nil, err
	}
	if err := requireInstalled("node"); err != nil {
		return nil, err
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
		Base        string   `json:"base"`
		AppDir      string   `json:"appDir"`
		Ignored     string   `json:"ignored"`
		File        string   `json:"file"`
		Compiled    []byte   `json:"compiled,omitempty"`
		External    []string `json:"external,omitempty"`
		PrivateName string   `json:"privateName"`
	}{root, appDir, dotocel.Path(appDir), p.file, p.compiled, p.external, privateName.String()})
	if err != nil {
		return nil, err
	}

	var output, log bytes.Buffer
	if err := process.Run(ctx, process.Command{
		Args:   []string{"node", path},
		Dir:    appDir,
		Stdin:  bytes.NewReader(input),
		Stdout: &output,
		Stderr: &log,
	}); err != nil {
		return nil, failure.New(failure.BuildFailed, "can't find the files %s uses", p.file).WithHint(buildHint).WithOutput(log.String()).WithCause(err)
	}

	var result struct {
		Files         []string `json:"files"`
		AppRootTraced bool     `json:"appRootTraced"`
		Validate      bool     `json:"validate"`
	}
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		return nil, err
	}
	if result.Validate {
		if _, err := compile(appDir, relative(appDir, p.file), nil); err != nil {
			return nil, err
		}
	}
	if result.AppRootTraced {
		progress.Warn(ctx, "the trace covers the entire app directory (%d files, %.1f MB). Use a fixed subdirectory for dynamic paths to avoid deploying unrelated files",
			len(result.Files), float64(traceSize(result.Files, p))/1e6)
	}
	return result.Files, nil
}

func traceSize(files []string, p program) int64 {
	var size int64
	for _, file := range files {
		if file == p.file && p.compiled != nil {
			size += int64(len(p.compiled))
		} else if info, err := os.Lstat(file); err == nil && info.Mode().IsRegular() {
			size += info.Size()
		}
	}
	return size
}
