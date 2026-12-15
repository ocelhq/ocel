package telemetry

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

func keep(t *testing.T, s spool, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := s.append(event{Name: name, UUID: uuid.New()}); err != nil {
			t.Error(err)
		}
	}
}

func namesIn(t *testing.T, s spool) []string {
	t.Helper()
	lines, err := s.read()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, line := range lines {
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatal(err)
		}
		names = append(names, e.Name)
	}
	return names
}

func serveFlush(t *testing.T, answer http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(answer)
	Key, Host = "phc_test", server.URL
	t.Cleanup(func() {
		server.Close()
		Key, Host = "", ""
	})
}

func TestSpool(t *testing.T) {
	t.Run("a full spool drops the oldest events", func(t *testing.T) {
		line, _ := json.Marshal(event{Name: "0", UUID: uuid.New()})
		s := newSpool(t.TempDir(), int64(3*(len(line)+1)))
		keep(t, s, "0", "1", "2", "3", "4")
		if got := namesIn(t, s); !slices.Equal(got, []string{"2", "3", "4"}) {
			t.Errorf("got %v", got)
		}
	})
	t.Run("commands running at once keep every event", func(t *testing.T) {
		s := newSpool(t.TempDir(), spoolMaxBytes)
		var group sync.WaitGroup
		for i := range 20 {
			group.Go(func() { keep(t, s, fmt.Sprint(i)) })
		}
		group.Wait()
		if got := namesIn(t, s); len(got) != 20 {
			t.Errorf("%d events, want 20", len(got))
		}
	})
	t.Run("an event kept during a flush is not lost", func(t *testing.T) {
		s := newSpool(t.TempDir(), spoolMaxBytes)
		keep(t, s, "early")
		serveFlush(t, func(http.ResponseWriter, *http.Request) { keep(t, s, "late") })
		if err := s.flush(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := namesIn(t, s); !slices.Equal(got, []string{"late"}) {
			t.Errorf("got %v, want only the late one", got)
		}
	})
	t.Run("two flushes at once send an event once", func(t *testing.T) {
		s := newSpool(t.TempDir(), spoolMaxBytes)
		keep(t, s, "deploy")
		var requests atomic.Int32
		serveFlush(t, func(http.ResponseWriter, *http.Request) {
			if requests.Add(1) == 1 {
				if err := s.flush(t.Context()); err != nil {
					t.Error(err)
				}
			}
		})
		if err := s.flush(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := requests.Load(); got != 1 {
			t.Errorf("%d requests, want 1", got)
		}
	})
}
