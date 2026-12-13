package main

import (
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestLambdaIsKeptRunningUntilTheAppsWorkIsDone(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "background")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	app := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-done:
		case <-r.Context().Done():
		}
	})}
	go app.Serve(listener)
	defer app.Close()

	work := newBackgroundWork(socket)
	if err := work.wait(t.Context(), time.Now().Add(50*time.Millisecond)); err == nil {
		t.Error("work that outlives the function went unnoticed")
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(done)
	}()
	started := time.Now()
	if err := work.wait(t.Context(), time.Now().Add(time.Minute)); err != nil || time.Since(started) < 50*time.Millisecond {
		t.Errorf("waited %s: %v", time.Since(started), err)
	}
}

func TestAnAppWithoutBackgroundWorkIsNotWaitedFor(t *testing.T) {
	work := newBackgroundWork(filepath.Join(t.TempDir(), "background"))
	if err := work.wait(t.Context(), time.Now().Add(time.Minute)); err != nil {
		t.Error(err)
	}
}
