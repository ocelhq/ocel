package interrupt

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestContext(t *testing.T) {
	t.Run("the first signal cancels and the second exits", func(t *testing.T) {
		signals := make(chan os.Signal)
		exited := make(chan struct{})
		ctx, stop := watch(t.Context(), signals, func() { close(exited) })
		defer stop()

		signals <- os.Interrupt
		<-ctx.Done()
		if !errors.Is(context.Cause(ctx), Err) {
			t.Errorf("cause = %v, want %v", context.Cause(ctx), Err)
		}
		select {
		case <-exited:
			t.Fatal("exited on the first signal")
		default:
		}

		signals <- os.Interrupt
		select {
		case <-exited:
		case <-time.After(time.Second):
			t.Fatal("did not exit on the second signal")
		}
	})
}
