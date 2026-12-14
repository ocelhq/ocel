package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/build/node"
	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/progress"
	runtime "github.com/ocelhq/ocel/pkg/runtime/node"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: buildnextjs <app dir> <output dir>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(appDir, outputDir string) error {
	ctx := progress.WithObserver(context.Background(), func(e progress.Event) { fmt.Println(e.Text) })
	if err := build.Run(ctx, node.Nextjs(), build.App{Dir: appDir, Release: os.Getenv("NEXT_DEPLOYMENT_ID")}, outputDir); err != nil {
		return err
	}
	output, err := buildoutput.Read(outputDir)
	if err != nil {
		return err
	}
	start := fmt.Sprintf("import { start } from \"./start.mjs\";\nawait start({ root: import.meta.dirname, entrypoint: %q, workingDirectory: %q, address: process.env.ADDRESS });\n",
		output.Function.Handler, output.Function.WorkingDirectory)
	for name, content := range map[string]string{"start.mjs": runtime.Start, "run.mjs": start} {
		if err := os.WriteFile(filepath.Join(buildoutput.FunctionDir(outputDir), name), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return output.Function.CreateLinks(buildoutput.FunctionDir(outputDir))
}
