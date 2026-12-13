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
	screen := terminal.Open(os.Stderr)
	ctx, stop := interrupt.Context(context.Background(), func() {
		process.KillAll()
		screen.Close()
		os.Exit(interrupt.ExitCode)
	})
	defer stop()

	code := command.Execute(ctx, os.Args[1:], os.Stdout, screen)
	screen.Close()
	os.Exit(code)
}
