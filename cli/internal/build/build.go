package build

import (
	"context"
	"os"

	"github.com/ocelhq/ocel/pkg/buildoutput"
)

type Builder func(context.Context, Input) (buildoutput.Function, error)

type Input struct {
	AppDir      string
	FunctionDir string
	Entrypoint  string
}

func Run(ctx context.Context, builder Builder, appDir, entrypoint, outputDir string) error {
	if err := prepareOutput(outputDir); err != nil {
		return err
	}
	function, err := builder(ctx, Input{
		AppDir:      appDir,
		FunctionDir: buildoutput.FunctionDir(outputDir),
		Entrypoint:  entrypoint,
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
	return os.MkdirAll(buildoutput.FunctionDir(outputDir), 0o755)
}
