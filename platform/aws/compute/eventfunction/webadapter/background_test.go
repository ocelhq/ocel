package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackgroundWork_wait(t *testing.T) {
	t.Run("Lambda is kept running until the app's work is done", func(t *testing.T) {
		socket := filepath.Join(socketDir(t), "background")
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
	})
	t.Run("an app without background work is not waited for", func(t *testing.T) {
		work := newBackgroundWork(filepath.Join(socketDir(t), "background"))
		if err := work.wait(t.Context(), time.Now().Add(time.Minute)); err != nil {
			t.Error(err)
		}
	})
}

func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ocel")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}
