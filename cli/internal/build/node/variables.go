package node

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

const modeVariable = "NODE_ENV"

//go:embed variables.mjs
var variablesScript string

func Variables(ctx context.Context, dir, environment string) (map[string]string, error) {
	return readEnvFiles(ctx, dir, environment, false)
}

func NextjsVariables(ctx context.Context, dir, environment string) (map[string]string, error) {
	return readEnvFiles(ctx, dir, environment, true)
}

func readEnvFiles(ctx context.Context, dir, environment string, nextjs bool) (map[string]string, error) {
	files := source.Dir{Path: dir}
	deployed := files.Existing([]string{".env", ".env." + environment})
	local := files.Existing([]string{".env.local", ".env." + environment + ".local"})
	if len(deployed)+len(local) == 0 {
		return nil, nil
	}
	if nextjs {
		if _, err := findWorkspace(dir, "next"); err != nil {
			return nil, err
		}
	}

	var read struct {
		Deployed map[string]string `json:"deployed"`
		Local    []string          `json:"local"`
	}
	if err := runVariablesScript(ctx, dir, map[string]any{"dir": dir, "deployed": deployed, "local": local, "nextjs": nextjs}, &read); err != nil {
		return nil, err
	}
	delete(read.Deployed, modeVariable)

	if len(read.Deployed) > 0 {
		progress.Note(ctx, "variables: %s", strings.Join(slices.Sorted(maps.Keys(read.Deployed)), ", "))
	}
	onlyLocal := slices.DeleteFunc(read.Local, func(name string) bool {
		_, ok := read.Deployed[name]
		return ok || name == modeVariable
	})
	if len(onlyLocal) > 0 {
		slices.Sort(onlyLocal)
		progress.Warn(ctx, "not deployed: %s are only in .local files", strings.Join(onlyLocal, ", "))
	}
	return read.Deployed, nil
}

func runVariablesScript(ctx context.Context, dir string, input, result any) error {
	if err := requireInstalled("node"); err != nil {
		return err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	var output, log bytes.Buffer
	if err := process.Run(ctx, process.Command{
		Args:   []string{"node", "--input-type=module", "--eval", variablesScript},
		Dir:    dir,
		Stdin:  bytes.NewReader(raw),
		Stdout: &output,
		Stderr: &log,
	}); err != nil {
		return failure.New(failure.BuildFailed, "can't read the .env files in %s", dir).WithHint(buildHint).WithOutput(log.String()).WithCause(err)
	}
	return json.Unmarshal(output.Bytes(), result)
}
