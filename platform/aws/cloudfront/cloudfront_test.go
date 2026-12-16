package cloudfront

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ocelhq/ocel/platform/aws/compute"
)

func distributionServer(t *testing.T, release string, serve http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(compute.ReleaseHeader) != "" {
			w.Header().Set(compute.ReleaseHeader, release)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		serve(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestAwaitRelease(t *testing.T) {
	t.Run("waits for consecutive ordinary responses after a CloudFront 503", func(t *testing.T) {
		var requests atomic.Int32
		url := distributionServer(t, "new", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" || r.Method != http.MethodHead {
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			}
			switch requests.Add(1) {
			case 1, 3:
				w.WriteHeader(http.StatusServiceUnavailable)
			default:
				w.WriteHeader(http.StatusOK)
			}
		})
		if err := awaitRelease(t.Context(), url, "new", 5*time.Second); err != nil {
			t.Fatal(err)
		}
		if got := requests.Load(); got != 5 {
			t.Fatalf("got %d ordinary requests, want 5", got)
		}
	})

	t.Run("an app can require authentication at its root", func(t *testing.T) {
		url := distributionServer(t, "new", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
		if err := awaitRelease(t.Context(), url, "new", 3*time.Second); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a stale release cannot pass by timing out", func(t *testing.T) {
		url := distributionServer(t, "old", func(w http.ResponseWriter, r *http.Request) {
			t.Error("checked the route before the release switched")
		})
		if err := awaitRelease(t.Context(), url, "new", 100*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want timeout", err)
		}
	})

	t.Run("a persistent 503 fails the deployment", func(t *testing.T) {
		url := distributionServer(t, "new", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		})
		if err := awaitRelease(t.Context(), url, "new", 100*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want timeout", err)
		}
	})

	t.Run("cancelling the wait stops an ordinary request", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		url := distributionServer(t, "new", func(w http.ResponseWriter, r *http.Request) {
			cancel()
			<-r.Context().Done()
		})
		if err := awaitRelease(ctx, url, "new", time.Second); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want cancellation", err)
		}
	})
}
