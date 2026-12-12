package build

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const outputEntry = "index.mjs"

type Builder func(context.Context, Input) error

type Input struct {
	AppDir     string
	OutputDir  string
	Entrypoint string
	Log        io.Writer
}

func Run(ctx context.Context, builder Builder, in Input) error {
	if in.Log == nil {
		in.Log = io.Discard
	}
	if err := prepareOutput(in.OutputDir); err != nil {
		return err
	}
	if err := builder(ctx, in); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(in.OutputDir, outputEntry)); err != nil {
		return errors.New("the builder wrote no " + outputEntry)
	}
	return nil
}

func prepareOutput(outputDir string) error {
	if err := os.RemoveAll(outputDir); err != nil {
		return err
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(filepath.Dir(outputDir), ".gitignore"), []byte("*\n"), 0o644)
}
