package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/ocelhq/ocel/cli/internal/command"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)

	if err := command.Execute(ctx); err != nil {
		os.Exit(1)
	}
}
