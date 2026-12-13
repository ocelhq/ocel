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
}

func byTag(tag string) request {
	return request{method: "POST", path: "/api/revalidate?tag=" + tag}
}

func byPath(path string) request {
	return request{method: "POST", path: "/api/revalidate?path=" + path}
}

func TestNextjsInstancesShareOneCache(t *testing.T) {
	fromPagesRouter := func(path string) request { return request{path: "/api/clear?revalidate=" + path} }
	wantShared(t, "nextjs", map[string]sharedCase{
		"a prerendered page by its data's tag": {"/tagged", byTag("tagged")},
		"a page prerendered on request":        {"/cached/pages/a", byPath("/cached/pages/a")},
		"a fetch":                              {"/cached/fetch", byTag("fetched")},
		"a fetch by its page's path":           {"/cached/fetch", byPath("/cached/fetch")},
		"a fetch on the edge runtime":          {"/api/edge-fetch", byTag("fetched")},
		"a pages router prerender":             {"/legacy/one", fromPagesRouter("/legacy/one")},
		"a pages router page on request":       {"/legacy/two", fromPagesRouter("/legacy/two")},
	})
}

var keptByCacheComponents = map[string]sharedCase{
	"a prerendered page by its tag":     {"/kept", byTag("kept")},
	"a prerendered page by its path":    {"/kept", byPath("/kept")},
	"a prerendered route by its tag":    {"/api/number", byTag("route")},
	"a prerendered route by its path":   {"/api/number", byPath("/api/number")},
	"a remote cache":                    {"/remote", byTag("remote")},
	"a remote cache by its page's path": {"/remote", byPath("/remote")},
}

func TestNextjsInstancesShareWhatCacheComponentsKeep(t *testing.T) {
	wantShared(t, "nextjs-cache-components", keptByCacheComponents)
}

func TestNextjsInstancesShareWhatAnAppsOwnCacheHandlersKeep(t *testing.T) {
	kept := t.TempDir()
	t.Setenv("CACHE_HANDLER_DIR", kept)
	cases := maps.Clone(keptByCacheComponents)
	cases["a default cache"] = sharedCase{"/memory", byTag("memory")}
	cases["a default cache by its page's path"] = sharedCase{"/memory", byPath("/memory")}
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
}

func wantShared(t *testing.T, app string, cases map[string]sharedCase) {
	t.Helper()
	first, second := serveTwice(t, app)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			before := numberOn(t, first, c.path)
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

func serveTwice(t *testing.T, app string) (first, second string) {
	t.Helper()
	appDir, functionDir, function := buildNextjsApp(t, app, "{}")
	storage := newStorage(t, appDir)
	return serveFunction(t, appDir, functionDir, function, storage), serveFunction(t, appDir, functionDir, function, storage)
}

func TestNextjsRevalidatesAnotherInstancesMemory(t *testing.T) {
	first, second := serveTwice(t, "nextjs-cache-components")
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
}

func TestNextjsServesWhatIsStaleWhileItRevalidates(t *testing.T) {
	cases := map[string]map[string]string{
		"nextjs":                  {"/tagged": "tagged", "/cached/fetch": "fetched"},
		"nextjs-cache-components": {"/kept": "kept", "/remote": "remote", "/memory": "memory", "/api/number": "route"},
	}
	for app, tags := range cases {
		appDir, functionDir, function := buildNextjsApp(t, app, "{}")
		ours := serveFunction(t, appDir, functionDir, function, newStorage(t, appDir))
		for path, tag := range tags {
			t.Run(path, func(t *testing.T) {
				before := numberOn(t, ours, path)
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
