package main

import (
	"context"
	"os"

	"github.com/ocelhq/ocel/cli/internal/command"
	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/cli/internal/terminal"
)

func main() {
	ctx, stop := interrupt.Context(context.Background(), func() {
		process.KillAll()
		os.Exit(interrupt.ExitCode)
	})
	defer stop()

	err := command.Execute(ctx)
	if err != nil {
		terminal.PrintFailure(os.Stderr, err)
	}
	os.Exit(command.ExitCode(err))
}
