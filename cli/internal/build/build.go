package build

import (
	"context"
	"os"

	"github.com/ocelhq/ocel/pkg/buildoutput"
)

type Builder func(context.Context, Input) (buildoutput.Output, error)

type VariablesReader func(ctx context.Context, dir, environment string) (map[string]string, error)

type Input struct {
	AppDir      string
	FunctionDir string
	StaticDir   string
	CacheDir    string
	Entrypoint  string
	Release     string
	Variables   map[string]string
}

type App struct {
	Dir        string
	Entrypoint string
	Release    string
	Variables  map[string]string
}

func Run(ctx context.Context, builder Builder, app App, outputDir string) error {
	if err := prepareOutput(outputDir); err != nil {
		return err
	}
	output, err := builder(ctx, Input{
		AppDir:      app.Dir,
		FunctionDir: buildoutput.FunctionDir(outputDir),
		StaticDir:   buildoutput.StaticDir(outputDir),
		CacheDir:    buildoutput.CacheDir(outputDir),
		Entrypoint:  app.Entrypoint,
		Release:     app.Release,
		Variables:   app.Variables,
	})
	if err != nil {
		return err
	}
	if err := buildoutput.Write(outputDir, output); err != nil {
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
