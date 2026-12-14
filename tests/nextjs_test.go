//go:build aws

package tests

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ocelhq/ocel/platform/aws/awstest"
)

var (
	releaseInPage = regexp.MustCompile(`data-dpl-id="([^"]+)"`)
	numberInPage  = regexp.MustCompile(`number (?:<!-- -->)?([0-9.]+)`)
	scriptInPage  = regexp.MustCompile(`/_next/static/[^"]+\.js[^"]*`)
)

func TestNextjsAppDeploysToAWS(t *testing.T) {
	ocel, err := filepath.Abs("../dist/bin/oc")
	if err != nil {
		t.Fatal(err)
	}
	awstest.DeleteBucketIfCreatedHere(t)
	for name, prefersWeb := range map[string]string{"on a web function": "on", "on a Lambda function": "off"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("OCEL_PREFER_LAMBDA_WEB_FUNCTIONS", prefersWeb)
			deploysNextjs(t, ocel)
		})
	}
}

func deploysNextjs(t *testing.T, ocel string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "nextjs")
	if err := os.CopyFS(dir, os.DirFS("apps/nextjs")); err != nil {
		t.Fatal(err)
	}
	configure(t, dir, "nextjs")
	write(t, filepath.Join(dir, ".env"), "GREETING=left out")
	write(t, filepath.Join(dir, ".env.production"), "GREETING=\"it's $NAME\"\nNAME=ocel")
	run(t, dir, "npm", "ci")
	t.Cleanup(func() { run(t, dir, ocel, "destroy", "--yes") })

	address := run(t, dir, ocel, "deploy")
	first := releaseOf(t, address, "")
	isKeptByCloudFront(t, address+"/blog/hello")
	isKeptByCloudFront(t, address+"/robots.txt")
	isKeptByCloudFront(t, address+scriptInPage.FindString(page(t, address+"/", nil)))
	isKeptByCloudFront(t, address+"/_next/image?"+url.Values{"url": {"/photo.png"}, "w": {"128"}, "q": {"75"}}.Encode())
	isNeverKept(t, address+"/time")
	isNeverKept(t, address+"/proxied/rewrite")
	clearsWhatItRevalidates(t, address, "/tagged", "tag=tagged")
	clearsWhatItRevalidates(t, address, "/cached/pages/one", "path=/cached/pages/one")

	posted := body(t, send(t, http.MethodPost, address+"/api/echo", strings.NewReader("hello")))
	if !strings.Contains(posted, `"bytes":5`) {
		t.Errorf("the app received %s, want 5 bytes", posted)
	}
	wantBody(t, address+"/api/greeting", "it's ocel")
	streams(t, address+"/stream")
	finishesAfterAnswering(t, address+"/api/after")

	if again := run(t, dir, ocel, "deploy"); again != address {
		t.Errorf("the URL moved from %s to %s", address, again)
	}
	second := releaseOf(t, address, "")
	if second == first {
		t.Errorf("%s is still live after the next deploy", first)
	}
	if got := releaseOf(t, address, first); got != first {
		t.Errorf("a visitor of %s is served by %s", first, got)
	}
	run(t, dir, ocel, "destroy", "--yes")
}

func releaseOf(t *testing.T, address, askedBy string) string {
	t.Helper()
	found := releaseInPage.FindStringSubmatch(page(t, address+"/", http.Header{"X-Deployment-Id": {askedBy}}))
	if found == nil {
		t.Fatalf("%s doesn't say which release it is", address)
	}
	return found[1]
}

func isKeptByCloudFront(t *testing.T, address string) {
	t.Helper()
	get(t, address, nil)
	if got := get(t, address, nil).Header.Get("X-Cache"); !strings.HasPrefix(got, "Hit") {
		t.Errorf("asked twice, %s is a %q", address, got)
	}
}

func isNeverKept(t *testing.T, address string) {
	t.Helper()
	get(t, address, nil)
	if got := get(t, address, nil).Header.Get("X-Cache"); strings.HasPrefix(got, "Hit") {
		t.Errorf("asked twice, %s is a %q", address, got)
	}
}

func clearsWhatItRevalidates(t *testing.T, address, path, what string) {
	t.Helper()
	const longest = 30 * time.Second
	number := func() string { return numberInPage.FindString(page(t, address+path, nil)) }
	before := number()
	if again := number(); before == "" || again != before {
		t.Fatalf("%s said %q, then %q", path, before, again)
	}
	revalidated := time.Now()
	body(t, send(t, http.MethodPost, address+"/api/revalidate?"+what, nil))
	for number() == before {
		if time.Since(revalidated) > longest {
			t.Errorf("%s is unchanged %s after revalidating %s", path, longest, what)
			return
		}
		time.Sleep(time.Second)
	}
}

func streams(t *testing.T, address string) {
	t.Helper()
	response := get(t, address, nil)
	started := time.Now()
	body(t, response)
	if took := time.Since(started); took < 500*time.Millisecond {
		t.Errorf("%s arrived whole, %s after its headers", address, took)
	}
}

func finishesAfterAnswering(t *testing.T, address string) {
	t.Helper()
	const asks = 5
	var got string
	for range asks {
		if got = page(t, address, nil); !strings.Contains(got, `"finished":0`) {
			return
		}
		time.Sleep(time.Second)
	}
	t.Errorf("the work left running never finishes: %s", got)
}

func page(t *testing.T, address string, headers http.Header) string {
	t.Helper()
	return body(t, get(t, address, headers))
}

func get(t *testing.T, address string, headers http.Header) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	if response.StatusCode != http.StatusOK {
		t.Errorf("%s answered %s", address, response.Status)
	}
	return response
}
