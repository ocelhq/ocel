package build

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/ocelhq/ocel/pkg/buildoutput"
)

type Builder func(context.Context, Input) (buildoutput.Function, error)

type Input struct {
	AppDir      string
	FunctionDir string
	Entrypoint  string
	Log         io.Writer
}

func Run(ctx context.Context, builder Builder, appDir, entrypoint, outputDir string, log io.Writer) error {
	if err := prepareOutput(outputDir); err != nil {
		return err
	}
	function, err := builder(ctx, Input{
		AppDir:      appDir,
		FunctionDir: buildoutput.FunctionDir(outputDir),
		Entrypoint:  entrypoint,
		Log:         log,
	})
	if err != nil {
		return err
	}
	if err := buildoutput.Write(outputDir, function); err != nil {
		return err
	}
	_, err = buildoutput.Read(outputDir)
	return err
}

func prepareOutput(outputDir string) error {
	if err := os.RemoveAll(outputDir); err != nil {
		return err
	}
	if err := os.MkdirAll(buildoutput.FunctionDir(outputDir), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(filepath.Dir(outputDir), ".gitignore"), []byte("*\n"), 0o644)
}
