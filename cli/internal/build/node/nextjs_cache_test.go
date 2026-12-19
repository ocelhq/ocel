package node

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"
)

type sharedCase struct {
	path       string
	revalidate request
	fetches    bool
}

func byTag(tag string) request {
	return request{method: "POST", path: "/api/revalidate?tag=" + tag}
}

func byPath(path string) request {
	return request{method: "POST", path: "/api/revalidate?path=" + path}
}

func TestNextjs_cache(t *testing.T) {
	t.Run("instances share one cache", func(t *testing.T) {
		fromPagesRouter := func(path string) request { return request{path: "/api/clear?revalidate=" + path} }
		wantShared(t, "nextjs", map[string]sharedCase{
			"a prerendered page by its data's tag": {path: "/tagged", revalidate: byTag("tagged")},
			"a page prerendered on request":        {path: "/cached/pages/a", revalidate: byPath("/cached/pages/a")},
			"a fetch":                              {path: "/cached/fetch", revalidate: byTag("fetched"), fetches: true},
			"a fetch by its page's path":           {path: "/cached/fetch", revalidate: byPath("/cached/fetch"), fetches: true},
			"a fetch on the edge runtime":          {path: "/api/edge-fetch", revalidate: byTag("fetched"), fetches: true},
			"a pages router prerender":             {path: "/legacy/one", revalidate: fromPagesRouter("/legacy/one")},
			"a pages router page on request":       {path: "/legacy/two", revalidate: fromPagesRouter("/legacy/two")},
		})
	})
	t.Run("instances share what cache components keep", func(t *testing.T) {
		wantShared(t, "nextjs-cache-components", keptByCacheComponents)
	})
	t.Run("instances share what an app's own cache handlers keep", func(t *testing.T) {
		kept := t.TempDir()
		t.Setenv("CACHE_HANDLER_DIR", kept)
		cases := maps.Clone(keptByCacheComponents)
		cases["a default cache"] = sharedCase{path: "/memory", revalidate: byTag("memory")}
		cases["a default cache by its page's path"] = sharedCase{path: "/memory", revalidate: byPath("/memory")}
		wantShared(t, "nextjs-cache-components", cases)

		entries, err := filepath.Glob(filepath.Join(kept, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		var tags []string
		for _, entry := range entries {
			raw, err := os.ReadFile(entry)
			if err != nil {
				t.Fatal(err)
			}
			var stored struct{ Tags []string }
			if err := json.Unmarshal(raw, &stored); err != nil {
				t.Fatal(err)
			}
			tags = append(tags, stored.Tags...)
		}
		for _, tag := range []string{"kept", "route", "memory", "remote"} {
			if !slices.Contains(tags, tag) {
				t.Errorf("the app's own handler kept %v, want %s too", tags, tag)
			}
		}
	})
	t.Run("revalidates another instance's memory", func(t *testing.T) {
		first, second, _ := serveTwice(t, "nextjs-cache-components")
		before := numberOn(t, second, "/memory")
		if got := numberOn(t, second, "/memory"); got != before {
			t.Fatalf("got %s then %s, want it cached", before, got)
		}
		revalidate(t, first, byTag("memory"))
		for deadline := time.Now().Add(5 * time.Second); numberOn(t, second, "/memory") == before; time.Sleep(100 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("the other instance still shows %s", before)
			}
		}
	})
	t.Run("serves what is stale while it revalidates", func(t *testing.T) {
		cases := map[string]map[string]string{
			"nextjs":                  {"/tagged": "tagged", "/cached/fetch": "fetched"},
			"nextjs-cache-components": {"/kept": "kept", "/remote": "remote", "/memory": "memory", "/api/number": "route"},
		}
		for app, tags := range cases {
			appDir, functionDir, function := buildNextjsApp(t, app, "{}")
			storage := newStorage(t, appDir)
			ours := serveFunction(t, appDir, functionDir, function, storage)
			for path, tag := range tags {
				t.Run(path, func(t *testing.T) {
					stored := storedFetches(storage)
					before := numberOn(t, ours, path)
					if path == "/cached/fetch" {
						awaitStoredFetch(storage, stored)
					}
					revalidate(t, ours, request{method: "POST", path: "/api/revalidate?later&tag=" + tag})
					if got := numberOn(t, ours, path); got != before {
						t.Errorf("got %s right away, want the stale %s", got, before)
					}
					time.Sleep(300 * time.Millisecond)
					after := numberOn(t, ours, path)
					if after == before {
						t.Errorf("still %s after it was revalidated", before)
					}
					if got := numberOn(t, ours, path); got != after {
						t.Errorf("got %s, want %s to stay cached", got, after)
					}
				})
			}
		}
	})
}

var keptByCacheComponents = map[string]sharedCase{
	"a prerendered page by its tag":     {path: "/kept", revalidate: byTag("kept")},
	"a prerendered page by its path":    {path: "/kept", revalidate: byPath("/kept")},
	"a prerendered route by its tag":    {path: "/api/number", revalidate: byTag("route")},
	"a prerendered route by its path":   {path: "/api/number", revalidate: byPath("/api/number")},
	"a remote cache":                    {path: "/remote", revalidate: byTag("remote")},
	"a remote cache by its page's path": {path: "/remote", revalidate: byPath("/remote")},
}

func wantShared(t *testing.T, app string, cases map[string]sharedCase) {
	t.Helper()
	first, second, storage := serveTwice(t, app)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			stored := storedFetches(storage)
			before := numberOn(t, first, c.path)
			if c.fetches {
				awaitStoredFetch(storage, stored)
			}
			if got := numberOn(t, second, c.path); got != before {
				t.Fatalf("the instances show %s and %s, want the same", before, got)
			}
			revalidate(t, first, c.revalidate)
			after := numberOn(t, first, c.path)
			if after == before {
				t.Errorf("the instance that revalidated still shows %s", before)
			}
			waitForNumber(t, second, c.path, after)
		})
	}
}

func serveTwice(t *testing.T, app string) (first, second, storage string) {
	t.Helper()
	appDir, functionDir, function := buildNextjsApp(t, app, "{}")
	storage = newStorage(t, appDir)
	return serveFunction(t, appDir, functionDir, function, storage), serveFunction(t, appDir, functionDir, function, storage), storage
}

func storedFetches(storage string) map[string]time.Time {
	entries, _ := os.ReadDir(filepath.Join(storage, "release", "cache", "fetches"))
	stored := map[string]time.Time{}
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && !beingWritten(entry.Name()) {
			stored[entry.Name()] = info.ModTime()
		}
	}
	return stored
}

func beingWritten(name string) bool { return filepath.Ext(name) != "" }

func awaitStoredFetch(storage string, before map[string]time.Time) {
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if !maps.Equal(storedFetches(storage), before) {
			return
		}
	}
}

func revalidate(t *testing.T, address string, r request) {
	t.Helper()
	if res := send(t, address, r); res.status != 200 {
		t.Fatalf("revalidating answered %d: %s", res.status, res.body)
	}
	time.Sleep(100 * time.Millisecond)
}

func waitForNumber(t *testing.T, address, path, want string) {
	t.Helper()
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if got = numberOn(t, address, path); got == want {
			return
		}
	}
	t.Errorf("the other instance shows %s, want %s", got, want)
}

var (
	reactMarker = regexp.MustCompile(`<!-- -->`)
	shownNumber = regexp.MustCompile(`(?:number|item \w+) ([\d.e-]+)`)
)

func numberOn(t *testing.T, address, path string) string {
	t.Helper()
	res, err := http.Get("http://" + address + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	found := shownNumber.FindStringSubmatch(reactMarker.ReplaceAllString(string(body), ""))
	if res.StatusCode != 200 || found == nil {
		t.Fatalf("%s answered %d without a number: %s", path, res.StatusCode, body)
	}
	return found[1]
}
