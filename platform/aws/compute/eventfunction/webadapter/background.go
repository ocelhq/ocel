package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"time"
)

const (
	backgroundVariable = "OCEL_BACKGROUND_SOCKET"
	backgroundSocket   = "/tmp/ocel-background.sock"
)

type backgroundWork struct {
	socket string
	client *http.Client
}

func newBackgroundWork(socket string) *backgroundWork {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}
	return &backgroundWork{socket: socket, client: &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}}
}

func (b *backgroundWork) wait(ctx context.Context, deadline time.Time) error {
	if _, err := os.Stat(b.socket); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://app/", nil)
	if err != nil {
		return err
	}
	response, err := b.client.Do(request)
	if err != nil {
		return fmt.Errorf("wait for the app's background work: %w", err)
	}
	return response.Body.Close()
}
