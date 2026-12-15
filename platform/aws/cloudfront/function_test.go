package cloudfront

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"testing"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/platform/aws/compute"
)

type viewerRequest struct {
	Method      string            `json:"method,omitempty"`
	URI         string            `json:"uri"`
	Headers     map[string]string `json:"headers,omitempty"`
	Cookies     map[string]string `json:"cookies,omitempty"`
	Querystring map[string]string `json:"querystring,omitempty"`
}

type routed struct {
	Origin        string `json:"origin"`
	URI           string `json:"uri"`
	Key           string `json:"key"`
	Shared        bool   `json:"shared"`
	Status        int    `json:"status"`
	Signed        bool   `json:"signed"`
	Secret        string `json:"secret"`
	Location      string `json:"location"`
	Authorization string `json:"authorization"`
	CacheControl  string `json:"cacheControl"`
	Edge          string `json:"edge"`
}

func exampleRelease() Release {
	edge := buildoutput.Edge{
		Immutable: []string{"/_next/static/"},
		Shared:    []string{"/", "/about", "/blog/*", "/docs/**", "/account", "/beta", "/image"},
		Never: []buildoutput.Rule{
			{Path: `^\/admin`},
			{Path: `^\/account$`, Missing: []buildoutput.Condition{{Type: "cookie", Key: "session"}}},
			{Path: `^\/beta$`, Has: []buildoutput.Condition{{Type: "query", Key: "on", Value: "y.s"}}},
		},
		VaryBy:         []string{"rsc", "next-router-prefetch"},
		AlsoVary:       []buildoutput.RequestParts{{Path: "/image", Query: []string{"url", "w"}, Accept: []string{"image/webp"}}},
		PrivateCookies: []string{"draft"},
	}
	edge.Release = buildoutput.ReleaseParameters{Header: "x-deployment-id", Query: "dpl"}
	return Release{ID: "new", Releases: map[string]compute.EdgeRelease{"new": {Host: "new.host"}, "old": {Host: "old.host"}}, Timeout: 30, Edge: edge}
}

func route(t *testing.T, r routes, requests ...viewerRequest) []routed {
	t.Helper()
	code, err := r.function()
	if err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]any{"code": string(code), "requests": requests})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "testdata/run.mjs")
	cmd.Stdin, cmd.Stderr = bytes.NewReader(input), os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var answers []routed
	if err := json.Unmarshal(raw, &answers); err != nil {
		t.Fatal(err)
	}
	return answers
}

func TestRoutes_function(t *testing.T) {
	t.Run("routes a request", func(t *testing.T) {
		shared := func(uri, key string) routed {
			return routed{Origin: "new.host", URI: uri, Key: key, Shared: true, Signed: true}
		}
		alone := func(uri string) routed { return routed{Origin: "new.host", URI: uri, Key: "unique", Signed: true} }
		cases := map[string]struct {
			request viewerRequest
			want    routed
		}{
			"a page":                               {viewerRequest{URI: "/about"}, shared("/about", "new||")},
			"a page with a trailing slash":         {viewerRequest{URI: "/about/"}, shared("/about/", "new||")},
			"a page for the router":                {viewerRequest{URI: "/about", Headers: map[string]string{"rsc": "1"}}, shared("/about", "new|1|")},
			"a dynamic page":                       {viewerRequest{URI: "/blog/a"}, shared("/blog/a", "new||")},
			"a page one level too deep":            {viewerRequest{URI: "/blog/a/b"}, alone("/blog/a/b")},
			"a page in a folder":                   {viewerRequest{URI: "/docs/a/b"}, shared("/docs/a/b", "new||")},
			"a folder itself":                      {viewerRequest{URI: "/docs"}, alone("/docs")},
			"a page nobody shares":                 {viewerRequest{URI: "/cart"}, alone("/cart")},
			"a POST":                               {viewerRequest{Method: "POST", URI: "/about"}, alone("/about")},
			"a draft":                              {viewerRequest{URI: "/about", Cookies: map[string]string{"draft": "x"}}, alone("/about")},
			"a page that needs a session":          {viewerRequest{URI: "/account"}, alone("/account")},
			"a page that needs a session, spelled": {viewerRequest{URI: "/%61ccount"}, alone("/%61ccount")},
			"a page that needs a session, with it": {viewerRequest{URI: "/account", Cookies: map[string]string{"session": "x"}}, shared("/account", "new||")},
			"a rule that asks for a query":         {viewerRequest{URI: "/beta", Querystring: map[string]string{"on": "%79es"}}, alone("/beta")},
			"a rule whose query differs":           {viewerRequest{URI: "/beta", Querystring: map[string]string{"on": "no"}}, shared("/beta", "new||")},
			"a file":                               {viewerRequest{URI: "/_next/static/a.js"}, routed{Origin: "files", URI: "/new/static/_next/static/a.js", Key: "file"}},
			"an older release's file":              {viewerRequest{URI: "/_next/static/a.js", Querystring: map[string]string{"dpl": "old"}}, routed{Origin: "files", URI: "/old/static/_next/static/a.js", Key: "file"}},
			"an older release's page":              {viewerRequest{URI: "/about", Headers: map[string]string{"x-deployment-id": "old"}}, routed{Origin: "old.host", URI: "/about", Key: "unique", Signed: true}},
			"a release that is gone":               {viewerRequest{URI: "/about", Headers: map[string]string{"x-deployment-id": "constructor"}}, shared("/about", "new||")},
			"a visitor who claims to be the edge":  {viewerRequest{URI: "/cart", Headers: map[string]string{"x-ocel-shared": "1"}}, alone("/cart")},
			"a check":                              {viewerRequest{URI: "/", Headers: map[string]string{"ocel-release": "?"}}, routed{Origin: "files", Status: 204}},
		}
		var names []string
		var requests []viewerRequest
		for name, c := range cases {
			names, requests = append(names, name), append(requests, c.request)
		}
		for i, got := range route(t, routesOf(exampleRelease()), requests...) {
			if want := cases[names[i]].want; got != want {
				t.Errorf("%s: got %+v, want %+v", names[i], got, want)
			}
		}
	})
	t.Run("keeps an answer for each thing it varies by", func(t *testing.T) {
		image := func(url, accept string) viewerRequest {
			return viewerRequest{URI: "/image", Headers: map[string]string{"accept": accept}, Querystring: map[string]string{"url": url, "w": "64", "other": accept}}
		}
		first := image("/a.png", "image/webp,*/*")
		slashed := first
		slashed.URI = "/image/"
		encoded := first
		encoded.URI = "/%69mage"
		answers := route(t, routesOf(exampleRelease()), first, image("/a.png", "text/html, image/webp"), image("/b.png", "image/webp"), image("/a.png", "*/*"), slashed, encoded)
		for i, want := range []bool{true, false, false, false, true, true} {
			if got := answers[i].Key == answers[0].Key; got != want || !answers[i].Shared {
				t.Errorf("request %d: shares the first one's answer: %t, want %t; %+v", i, got, want, answers[i])
			}
		}
	})
	t.Run("shares nothing when it cannot tell", func(t *testing.T) {
		unreadable := exampleRelease()
		unreadable.Edge.Never = []buildoutput.Rule{{Path: "(?<=lookbehind"}}
		for name, r := range map[string]routes{
			"a rule it can't read": routesOf(unreadable),
			"more rules than fit":  routesOf(exampleRelease()).withoutShared(),
		} {
			answers := route(t, r, viewerRequest{URI: "/about"}, viewerRequest{URI: "/_next/static/a.js"})
			if answers[0].Shared || answers[0].Key != "unique" || answers[1].Origin != "files" {
				t.Errorf("%s: got %+v", name, answers)
			}
		}
	})
	t.Run("tells a release its secret instead of signing", func(t *testing.T) {
		release := exampleRelease()
		release.Releases["new"] = compute.EdgeRelease{Host: "new.host", Secret: "hush"}
		answers := route(t, routesOf(release), viewerRequest{URI: "/about"}, viewerRequest{URI: "/about", Querystring: map[string]string{"dpl": "old"}}, viewerRequest{URI: "/_next/static/a.js"})
		if answers[0].Secret != "hush" || answers[0].Signed {
			t.Errorf("the new release: got %+v", answers[0])
		}
		if answers[1].Secret != "" || !answers[1].Signed || answers[2].Secret != "" {
			t.Errorf("the others: got %+v", answers[1:])
		}
	})
	t.Run("sends every other domain to the first", func(t *testing.T) {
		release := exampleRelease()
		release.Domains = []string{"example.com", "www.example.com"}
		answers := route(t, routesOf(release),
			viewerRequest{URI: "/about", Headers: map[string]string{"host": "www.example.com"}, Querystring: map[string]string{"a": "1%202"}},
			viewerRequest{URI: "/about", Headers: map[string]string{"host": "example.com"}},
			viewerRequest{URI: "/about"},
			viewerRequest{URI: "/", Headers: map[string]string{"host": "www.example.com", "ocel-release": "?"}},
		)
		if got := answers[0]; got.Status != 308 || got.Location != "https://example.com/about?a=1%202" || got.CacheControl != "no-store" {
			t.Errorf("another domain: got %+v", got)
		}
		for i, name := range []string{"the first domain", "the distribution's own"} {
			if got := answers[i+1]; got.Status != 0 || got.Origin != "new.host" {
				t.Errorf("%s: got %+v", name, got)
			}
		}
		if got := answers[3]; got.Status != 204 {
			t.Errorf("a check on another domain: got %+v", got)
		}
	})
	t.Run("sends everything to the release of an app that isn't Next.js", func(t *testing.T) {
		release := Release{ID: "new", Releases: map[string]compute.EdgeRelease{"new": {Host: "new.host"}}, Timeout: 30, Domains: []string{"example.com"}}
		answers := route(t, routesOf(release), viewerRequest{URI: "/"}, viewerRequest{Method: "POST", URI: "/api/orders"}, viewerRequest{URI: "/_next/static/a.js"})
		for i, got := range answers {
			if got.Origin != "new.host" || got.Key != "unique" || got.Shared {
				t.Errorf("request %d: got %+v", i, got)
			}
		}
	})
	t.Run("passes the viewer's authorization to an open release", func(t *testing.T) {
		release := Release{ID: "new", Releases: map[string]compute.EdgeRelease{"new": {Host: "new.host", Open: true}}, Timeout: 30, Domains: []string{"example.com"}}
		answers := route(t, routesOf(release), viewerRequest{URI: "/api/orders", Headers: map[string]string{"authorization": "Bearer abc"}})
		if got := answers[0]; got.Signed || got.Secret != "" || got.Authorization != "Bearer abc" {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("answers a check with its name", func(t *testing.T) {
		r := routesOf(exampleRelease())
		r.Name = "ocel-shop-production-web"
		answers := route(t, r, viewerRequest{URI: "/", Headers: map[string]string{"ocel-release": "?"}})
		if got := answers[0]; got.Status != 204 || got.Edge != "ocel-shop-production-web" {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("uses only syntax CloudFront runs", func(t *testing.T) {
		if found := regexp.MustCompile(`(const|let|var)\s*[{\[]`).FindString(functionSource); found != "" {
			t.Errorf("CloudFront can't run destructuring: %q", found)
		}
	})
}
