package main

import (
	"context"
	"os"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/command"
	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/cli/internal/process"
)

func main() {
	ctx, stop := interrupt.Context(context.Background(), func() {
		process.KillAll()
		os.Exit(interrupt.ExitCode)
	})
	defer stop()

	err := command.Execute(ctx)
	if err != nil {
		clierror.Print(os.Stderr, err)
	}
	os.Exit(clierror.ExitCode(err))
}
