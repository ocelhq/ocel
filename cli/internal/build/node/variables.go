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
	return readEnvFile(ctx, dir, environment, false)
}

func NextjsVariables(ctx context.Context, dir, environment string) (map[string]string, error) {
	return readEnvFile(ctx, dir, environment, true)
}

func readEnvFile(ctx context.Context, dir, environment string, nextjs bool) (map[string]string, error) {
	file := ".env." + environment
	app := source.Dir{Path: dir}
	if !app.Has(file) {
		return nil, nil
	}
	if err := requireInstalled("node"); err != nil {
		return nil, err
	}
	args := []string{"node", "--input-type=module", "--eval", variablesScript, "--", file}
	if nextjs {
		if _, err := findWorkspace(dir, "next"); err != nil {
			return nil, err
		}
		args = append(args, "nextjs")
	}

	var output, log bytes.Buffer
	if err := process.Run(ctx, process.Command{
		Args:   args,
		Dir:    dir,
		Stdout: &output,
		Stderr: &log,
	}); err != nil {
		return nil, failure.New(failure.BuildFailed, "can't read %s in %s", file, dir).WithHint(buildHint).WithOutput(log.String()).WithCause(err)
	}
	var variables map[string]string
	if err := json.Unmarshal(output.Bytes(), &variables); err != nil {
		return nil, err
	}
	delete(variables, modeVariable)
	if len(variables) > 0 {
		progress.Note(ctx, "variables: %s", strings.Join(slices.Sorted(maps.Keys(variables)), ", "))
	}
	return variables, nil
}
