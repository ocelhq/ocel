package interrupt

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
)

const ExitCode = 130

var Err = errors.New("interrupted")

func Context(parent context.Context, exit func()) (context.Context, context.CancelFunc) {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	return watch(parent, signals, exit)
}

func watch(parent context.Context, signals <-chan os.Signal, exit func()) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	go func() {
		<-signals
		cancel(Err)
		<-signals
		exit()
	}()
	return ctx, func() { cancel(nil) }
}
