package node

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"maps"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/dotocel"
	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/runtime/node"
)

type request struct {
	method  string
	path    string
	headers map[string]string
	body    string
	differs []string
}

type response struct {
	status  int
	headers map[string][]string
	body    string
}

var nextjsRequests = map[string]request{
	"a static page":                         {path: "/"},
	"a static page without its body":        {method: "HEAD", path: "/"},
	"a static page for the router":          {path: "/", headers: rsc},
	"a static page's segment":               {path: "/", headers: segment("/_tree")},
	"a prerendered page":                    {path: "/blog/hello"},
	"a prerendered page for the router":     {path: "/blog/hello", headers: rsc},
	"a prerendered page's segment":          {path: "/blog/hello", headers: segment("/_tree")},
	"a page prerendered on request":         {path: "/blog/later"},
	"a page with an encoded parameter":      {path: "/blog/a%20b%2Fc"},
	"a page behind a slash":                 {path: "/blog/hello/"},
	"a page behind repeated slashes":        {path: "//blog//hello?a=1"},
	"a page with closed parameters":         {path: "/closed/known"},
	"a page with an encoded name":           {path: "/closed/sticks%20%26%20stones"},
	"that page for the router":              {path: "/closed/sticks%20%26%20stones", headers: rsc},
	"that page spelled as a link has it":    {path: "/closed/sticks%20&%20stones"},
	"that page spelled in another way":      {path: "/closed/%73ticks%20%26%20stones"},
	"a rewrite only with a slash":           {path: "/slashed/hello"},
	"a redirect only with a slash":          {path: "/old-slashed/hello"},
	"a rewrite to that page":                {path: "/shut/sticks%20%26%20stones"},
	"a page outside its closed parameters":  {path: "/closed/unknown"},
	"a dynamic page":                        {path: "/time?a=1&b=two%20words&b=three+more"},
	"a dynamic page for the router":         {path: "/time?a=1", headers: rsc},
	"an optional catch-all without a path":  {path: "/docs"},
	"an optional catch-all":                 {path: "/docs/a/b%20c"},
	"a page whose interception was skipped": {path: "/photos/1"},
	"an intercepted page": {path: "/photos/1", headers: map[string]string{
		"rsc": "1", "next-url": "/photos",
	}},
	"a page that redirects":                {path: "/redirects?to=/time"},
	"a page that redirects the router":     {path: "/redirects?to=/time", headers: rsc},
	"a page that breaks":                   {path: "/broken"},
	"a page the proxy swaps for another":   {path: "/items/one", headers: map[string]string{"x-swap": "known"}, differs: []string{"X-Nextjs-Cache"}},
	"a page swapped for the router":        {path: "/items/one", headers: map[string]string{"x-swap": "known", "rsc": "1"}},
	"a page that isn't found":              {path: "/missing"},
	"a path nothing serves":                {path: "/nothing/here"},
	"an image nothing serves":              {path: "/nothing.png", headers: map[string]string{"sec-fetch-dest": "image"}},
	"a script nothing serves":              {path: "/_next/static/nothing.js"},
	"a path that can't be decoded":         {path: "/blog/%E0%A4%A"},
	"a post to a static page":              {method: "POST", path: "/", differs: []string{"Vary"}},
	"a page on the edge runtime":           {path: "/edge?name=me"},
	"a route":                              {path: "/api/echo?a=1&a=2", differs: []string{"Vary"}},
	"a route with a body":                  {method: "POST", path: "/api/echo", body: strings.Repeat("x", 100_000), differs: []string{"Vary"}},
	"a route without that method":          {method: "PATCH", path: "/api/echo", differs: []string{"Vary"}},
	"a route asked for its methods":        {method: "OPTIONS", path: "/api/echo", differs: []string{"Vary"}},
	"a route with two cookies":             {path: "/api/cookies", differs: []string{"Vary"}},
	"a route on the edge runtime":          {method: "POST", path: "/api/edge", body: "12345"},
	"a static route":                       {path: "/feed", differs: []string{"Vary"}},
	"a sitemap":                            {path: "/sitemap.xml", differs: metadataDiffers},
	"an icon":                              {path: "/icon.svg", differs: metadataDiffers},
	"data of an app router page":           {path: "/_next/data/BUILD/time.json", headers: data, differs: []string{"Cache-Control", "Content-Type", "Vary", "X-Powered-By", "X-Nextjs-Matched-Path", "body"}},
	"a pages router page for the router":   {path: "/legacy", headers: rsc, differs: staticPageDiffers},
	"a generated image":                    {path: "/card.png", differs: []string{"Vary"}},
	"an image":                             {path: image("/photo.png", "128", "75"), headers: webp, differs: []string{"Accept-Ranges"}},
	"an image for an old browser":          {path: image("/photo.png", "128", "75")},
	"an image without its body":            {method: "HEAD", path: image("/photo.png", "128", "75"), headers: webp},
	"an image that is kept":                {path: image("/photo.png", "128", "75"), headers: webp},
	"an image of a width nobody uses":      {path: image("/photo.png", "129", "75")},
	"an image of a quality nobody uses":    {path: image("/photo.png", "128", "12")},
	"an image of nothing":                  {path: image("/none.png", "128", "75")},
	"an image of a page":                   {path: image("/plain.html", "128", "75")},
	"an image from elsewhere":              {path: image("https://example.com/a.png", "128", "75")},
	"an image of a vector":                 {path: image("/icon.svg", "128", "75")},
	"an image behind a redirect":           {path: image("/old-photo.png", "128", "75")},
	"a static route without its body":      {method: "HEAD", path: "/feed", differs: []string{"Vary"}},
	"a file":                               {path: "/robots.txt"},
	"a file without its body":              {method: "HEAD", path: "/robots.txt"},
	"part of a file":                       {path: "/robots.txt", headers: map[string]string{"range": "bytes=0-3"}},
	"a file with a space in its name":      {path: "/files/with%20space.json"},
	"an html file":                         {path: "/plain.html"},
	"a post to a file":                     {method: "POST", path: "/robots.txt", differs: []string{"Cache-Control", "Content-Type", "X-Powered-By", "body"}},
	"a permanent redirect":                 {path: "/old-blog/hello?a=1"},
	"a temporary redirect":                 {path: "/temporary?a=1"},
	"a redirect for a cookie":              {path: "/only-for-cookie", headers: map[string]string{"cookie": "beta=hello"}},
	"a redirect for a missing cookie":      {path: "/only-for-cookie"},
	"a rewrite before files":               {path: "/robots-alias"},
	"a rewrite after files":                {path: "/articles/hello"},
	"a rewrite after files for the router": {path: "/articles/hello", headers: rsc},
	"a rewrite to another server":          {method: "POST", path: "/elsewhere/a/b?c=1", body: "hello"},
	"the proxy's own answer":               {path: "/proxied/answer"},
	"the proxy's redirect":                 {path: "/proxied/redirect"},
	"the proxy's redirect for the router":  {path: "/proxied/redirect", headers: rsc},
	"the proxy's rewrite":                  {path: "/proxied/rewrite?a=1"},
	"the proxy's rewrite for the router":   {path: "/proxied/rewrite?a=1", headers: rsc},
	"the proxy's failure":                  {path: "/proxied/broken", differs: []string{"Accept-Ranges", "X-Powered-By", "body"}},
	"the proxy on a path nothing serves":   {path: "/proxied/nothing"},
	"the proxy asked by a header":          {path: "/blog/hello", headers: map[string]string{"x-ask-proxy": "1"}},
	"headers only next.js may send":        {path: "/time", headers: map[string]string{"x-middleware-rewrite": "/api/echo", "x-matched-path": "/api/echo", "x-middleware-subrequest": "proxy:proxy:proxy:proxy:proxy"}},
	"a pages router static page":           {path: "/legacy", differs: []string{"Accept-Ranges", "Cache-Control", "X-Powered-By"}},
	"a prerender the proxy leads to":       {path: "/proxied/item"},
	"that prerender's data":                {path: "/_next/data/BUILD/proxied/item.json", headers: data},
	"data the proxy leads nowhere":         {path: "/_next/data/BUILD/proxied/nowhere.json", headers: data},
	"a prefetch of a page's data":          {path: "/_next/data/BUILD/legacy/server.json?a=1", headers: prefetchedData},
	"a prefetch of a prerender's data":     {path: "/_next/data/BUILD/legacy/one.json?id=one", headers: prefetchedData},
	"a pages router static page's data":    {path: "/_next/data/BUILD/legacy.json", headers: data, differs: []string{"Content-Type", "X-Powered-By", "body"}},
	"a pages router page":                  {path: "/legacy/server?a=1"},
	"a pages router page's data":           {path: "/_next/data/BUILD/legacy/server.json?a=1", headers: data},
	"a pages router prerender":             {path: "/legacy/one"},
	"a pages router prerender's data":      {path: "/_next/data/BUILD/legacy/one.json?id=one", headers: data},
	"a pages router page not found":        {path: "/legacy/none"},
	"a pages router page's data not found": {path: "/_next/data/BUILD/legacy/none.json?id=none", headers: data},
	"data of a page nothing serves":        {path: "/_next/data/BUILD/nothing.json", headers: data},
	"data of another build":                {path: "/_next/data/other/legacy/one.json", headers: data},
	"a pages router route":                 {method: "POST", path: "/api/me?a=1", headers: map[string]string{"content-type": "application/json"}, body: `{"b":2}`},
	"a pages router revalidation":          {path: "/api/me?revalidate=/legacy/one"},
}

var (
	rsc  = map[string]string{"rsc": "1"}
	webp = map[string]string{"accept": "image/webp,*/*"}
	data = map[string]string{"x-nextjs-data": "1"}

	changesEveryTime = regexp.MustCompile(`0\.\d{6,}|"[\w-]{21}[vm]"|"?digest"?\\?":\\?"\d+|127\.0\.0\.1:\d+|localhost:\d+`)
	notCompared      = []string{"Date", "Connection", "Keep-Alive", "Transfer-Encoding", "Content-Length", "Etag", "Last-Modified"}
)

func image(url, width, quality string) string {
	return "/_next/image?" + neturl.Values{"url": {url}, "w": {width}, "q": {quality}}.Encode()
}

func segment(name string) map[string]string {
	return map[string]string{"rsc": "1", "next-router-prefetch": "1", "next-router-segment-prefetch": name}
}

func TestNextjs(t *testing.T) {
	t.Run("an app answers as Next.js does", func(t *testing.T) {
		reference, ours, buildID := serveNextjsApp(t, "nextjs", "{}")
		compareAnswers(t, nextjsRequests, reference, ours, buildID)
		t.Run("a server action without javascript", func(t *testing.T) {
			wantSameResponse(t, submitAction(t, ours), submitAction(t, reference), nil)
		})
		t.Run("a page that streams", func(t *testing.T) { wantStreamed(t, ours) })
		t.Run("a page for a browser that decompresses", func(t *testing.T) {
			gzip := map[string]string{"accept-encoding": "gzip"}
			for path, want := range map[string]string{"/time": "gzip", "/robots.txt": "", "/stream": "gzip"} {
				if got := send(t, ours, request{path: path, headers: gzip}).headers["Content-Encoding"]; strings.Join(got, "") != want {
					t.Errorf("%s is encoded as %q, want %q", path, got, want)
				}
			}
		})
		t.Run("work after the answer", func(t *testing.T) {
			send(t, ours, request{path: "/api/after"})
			time.Sleep(time.Second)
			if got := send(t, ours, request{path: "/api/after"}).body; got != `{"finished":1}` {
				t.Errorf("got %s, want the first request's work finished", got)
			}
		})
	})
	t.Run("an app with cache components answers as Next.js does", func(t *testing.T) {
		reference, ours, buildID := serveNextjsApp(t, "nextjs-cache-components", "{}")
		compareAnswers(t, cacheComponentsRequests, reference, ours, buildID)
	})
	t.Run("an app with only the pages router answers as Next.js does", func(t *testing.T) {
		reference, ours, buildID := serveNextjsApp(t, "nextjs-pages", "{}")
		compareAnswers(t, pagesNextjsRequests, reference, ours, buildID)
	})
	t.Run("an app with only the pages router under a base path answers as Next.js does", func(t *testing.T) {
		reference, ours, buildID := serveNextjsApp(t, "nextjs-pages", `{"basePath": "/shop"}`)
		requests := map[string]request{}
		for name, req := range pagesNextjsRequests {
			req.path = strings.Replace("/shop"+req.path, "/shop/?", "/shop?", 1)
			requests[name] = req
		}
		compareAnswers(t, requests, reference, ours, buildID)
	})
	t.Run("a proxy that skips normalizing answers as Next.js does", func(t *testing.T) {
		reference, ours, buildID := serveNextjsApp(t, "nextjs-pages", `{"skipProxyUrlNormalize": true}`)
		compareAnswers(t, pagesNextjsRequests, reference, ours, buildID)
	})
	t.Run("an app built with webpack answers as Next.js does", func(t *testing.T) {
		t.Setenv("IS_WEBPACK_TEST", "1")
		reference, ours, buildID := serveNextjsApp(t, "nextjs-pages", "{}")
		compareAnswers(t, pagesNextjsRequests, reference, ours, buildID)
	})
	t.Run("an app that keeps trailing slashes answers as Next.js does", func(t *testing.T) {
		reference, ours, buildID := serveNextjsApp(t, "nextjs", `{"skipTrailingSlashRedirect": true}`)
		compareAnswers(t, map[string]request{
			"a rewrite":                             {path: "/articles/hello"},
			"a rewrite with a slash":                {path: "/articles/hello/"},
			"a rewrite of an address with a slash":  {path: "/slashed/hello/"},
			"that address without the slash":        {path: "/slashed/hello"},
			"a redirect of an address with a slash": {path: "/old-slashed/hello/"},
			"that redirect without the slash":       {path: "/old-slashed/hello"},
		}, reference, ours, buildID)
	})
	t.Run("an app with a base path and languages answers as Next.js does", func(t *testing.T) {
		reference, ours, buildID := serveNextjsApp(t, "nextjs", `{"basePath": "/shop", "trailingSlash": true, "i18n": {"locales": ["en", "fr"], "defaultLocale": "en"}}`)
		compareAnswers(t, movedNextjsRequests, reference, ours, buildID)
	})
	t.Run("refuses", func(t *testing.T) {
		cases := map[string]struct{ config, message, hint string }{
			"a static export":       {`{"output": "export"}`, `this app sets output: "export", and static exports aren't supported yet`, `remove output: "export" from the Next.js config`},
			"its own cache handler": {`{"cacheHandler": "MODULE"}`, "this app sets cacheHandler, and ocel brings its own cache", "remove cacheHandler from the Next.js config"},
			"its own adapter":       {`{"adapterPath": "MODULE"}`, "the build script didn't build this app for ocel", `make sure it runs "next build", and remove adapterPath from the Next.js config`},
		}
		appDir := installNextjsApp(t, "nextjs")
		module := filepath.Join(t.TempDir(), "module.mjs")
		if err := writeFile(module, []byte(`export default { name: "its own" };`)); err != nil {
			t.Fatal(err)
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				quoted, _ := json.Marshal(module)
				t.Setenv("NEXTJS_TEST_CONFIG", strings.Replace(c.config, `"MODULE"`, string(quoted), 1))
				_, _, _, err := buildIn(t, appDir, Nextjs())
				wantFailure(t, err, c.message, c.hint)
			})
		}
	})
	t.Run("refuses before building", func(t *testing.T) {
		cases := map[string]struct{ version, scripts, message, hint string }{
			"an old version":  {"16.1.9", `{"build": "next build"}`, "Next.js 16.1.9 is too old; ocel needs 16.2 or newer", "upgrade it with npx next upgrade"},
			"no build script": {"16.2.0", `{}`, `package.json has no "build" script`, `add "build": "next build" to its scripts`},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				for path, content := range map[string]string{
					"package.json":                   `{"scripts": ` + c.scripts + `, "dependencies": {"next": "` + c.version + `"}}`,
					"package-lock.json":              "{}",
					"node_modules/next/package.json": `{"version": "` + c.version + `"}`,
				} {
					if err := writeFile(filepath.Join(dir, path), []byte(content)); err != nil {
						t.Fatal(err)
					}
				}
				_, _, _, err := buildIn(t, dir, Nextjs())
				wantFailure(t, err, c.message, c.hint)
			})
		}
	})
}

var metadataDiffers = []string{"Accept-Ranges", "Vary", "X-Nextjs-Cache"}

var prefetchedData = map[string]string{"x-nextjs-data": "1", "x-middleware-prefetch": "1"}

var movedNextjsRequests = map[string]request{
	"a path outside the base path":          {path: "/time"},
	"the base path":                         {path: "/shop"},
	"the base path behind a slash":          {path: "/shop/"},
	"a page with an encoded name":           {path: "/shop/closed/sticks%20%26%20stones/"},
	"a page without its slash":              {path: "/shop/time?a=1"},
	"a page":                                {path: "/shop/time/?a=1"},
	"a page for the router":                 {path: "/shop/time/?a=1", headers: rsc},
	"a prerendered page":                    {path: "/shop/blog/hello/"},
	"a prerendered page in a language":      {path: "/shop/fr/blog/hello/"},
	"a page that redirects":                 {path: "/shop/redirects/?to=/time"},
	"a path nothing serves":                 {path: "/shop/nothing/"},
	"a path nothing serves in a language":   {path: "/shop/fr/nothing/"},
	"a file":                                {path: "/shop/robots.txt"},
	"a route":                               {path: "/shop/api/echo/?a=1", differs: []string{"Vary"}},
	"a redirect":                            {path: "/shop/old-blog/hello/"},
	"a rewrite":                             {path: "/shop/articles/hello/"},
	"a rewrite that ends in a slash":        {path: "/shop/shut/sticks%20%26%20stones/"},
	"a rewrite of an address with a slash":  {path: "/shop/slashed/hello/"},
	"a redirect of an address with a slash": {path: "/shop/old-slashed/hello/"},
	"a rewrite to a dynamic page":           {path: "/shop/articles/later/"},
	"a rewrite for the router":              {path: "/shop/articles/hello/", headers: rsc},
	"a page that is missing a language":     {path: "/shop/fr/time/", differs: []string{"X-Proxy-Saw"}},
	"a file in a language":                  {path: "/shop/fr/robots.txt"},
	"a file in the default language":        {path: "/shop/en/robots.txt"},
	"a page in the default language":        {path: "/shop/en/time/"},
	"a pages router page not found":         {path: "/shop/fr/legacy/none/", differs: []string{"X-Proxy-Saw"}},
	"a pages router route":                  {method: "POST", path: "/shop/api/me/?a=1", headers: map[string]string{"content-type": "application/json"}, body: `{"b":2}`},
	"the front page in a language":          {path: "/shop/fr/"},
	"a page in an unknown language":         {path: "/shop/de/legacy/server/"},
	"a script":                              {path: "/shop/_next/static/BUILD/_buildManifest.js", differs: []string{"Cache-Control"}},
	"a script the proxy leads to":           {path: "/shop/proxied/to/_next/static/BUILD/_buildManifest.js"},
	"a file the proxy leads to":             {path: "/shop/proxied/to/robots.txt"},
	"a route the proxy leads to":            {path: "/shop/proxied/to/api/cookies/", differs: []string{"Vary"}},
	"a pages router route it leads to":      {path: "/shop/proxied/to/api/me/"},
	"a script in the default language":      {path: "/shop/en/_next/static/BUILD/_buildManifest.js"},
	"a missing script in a language":        {path: "/shop/fr/_next/static/BUILD/_buildManifest.js"},
	"a pages router route in a language":    {path: "/shop/fr/api/me/"},
	"that route in the default language":    {path: "/shop/en/api/me/"},
	"the proxy's redirect":                  {path: "/shop/proxied/redirect/"},
	"the proxy's rewrite":                   {path: "/shop/proxied/rewrite/"},
	"a pages router static page":            {path: "/shop/legacy/", differs: []string{"Accept-Ranges", "Cache-Control", "X-Powered-By"}},
	"that page in a language":               {path: "/shop/fr/legacy/", differs: []string{"X-Proxy-Saw", "Accept-Ranges", "Cache-Control", "X-Powered-By"}},
	"a pages router page":                   {path: "/shop/legacy/server/"},
	"that page for a french visitor":        {path: "/shop/", headers: map[string]string{"accept-language": "fr"}},
	"a pages router page in a language":     {path: "/shop/fr/legacy/server/", differs: []string{"X-Proxy-Saw"}},
	"a pages router page's data":            {path: "/shop/_next/data/BUILD/fr/legacy/server.json", headers: data, differs: []string{"X-Proxy-Saw"}},
	"a prerender the proxy leads to":        {path: "/shop/proxied/item/"},
	"that prerender's data":                 {path: "/shop/_next/data/BUILD/en/proxied/item.json", headers: data},
	"data the proxy leads nowhere":          {path: "/shop/_next/data/BUILD/en/proxied/nowhere.json", headers: data},
	"a prefetch of a page's data":           {path: "/shop/_next/data/BUILD/en/legacy/server.json?a=1", headers: prefetchedData},
	"a prefetch of a prerender's data":      {path: "/shop/_next/data/BUILD/en/legacy/one.json?id=one", headers: prefetchedData},
	"a pages router prerender":              {path: "/shop/legacy/one/"},
	"data without a language":               {path: "/shop/_next/data/BUILD/legacy/server.json", headers: data},
	"a prerender's data in no language":     {path: "/shop/_next/data/BUILD/legacy/one.json?id=one", headers: data},
	"data of a page in no language":         {path: "/shop/_next/data/BUILD/legacy/two.json?id=two"},
	"a pages router prerender's data":       {path: "/shop/_next/data/BUILD/en/legacy/one.json?id=one", headers: data},
}

var cacheComponentsRequests = map[string]request{
	"a partly prerendered page":                           {path: "/"},
	"a partly prerendered page for the router":            {path: "/", headers: rsc},
	"a partly prerendered page's segments":                {path: "/", headers: segment("/_tree")},
	"a partly prerendered page's page segment":            {path: "/", headers: segment("/__PAGE__")},
	"a partly prerendered page without its body":          {method: "HEAD", path: "/"},
	"a page made of a cache":                              {path: "/kept"},
	"a page made of a cache for the router":               {path: "/kept", headers: rsc},
	"a page with a known parameter":                       {path: "/items/one"},
	"a page with a known parameter's segments":            {path: "/items/one", headers: segment("/_tree")},
	"a page with a new parameter":                         {path: "/items/two"},
	"a page with a new parameter for the router":          {path: "/items/three", headers: rsc},
	"a page with a new parameter's segments":              {path: "/items/four", headers: segment("/_tree")},
	"a page with a new parameter that is asked for twice": {path: "/items/two"},
	"a page the proxy swaps for another":                  {path: "/items/one", headers: map[string]string{"x-swap": "known"}, differs: []string{"X-Nextjs-Cache"}},
	"a page swapped for the router":                       {path: "/items/one", headers: map[string]string{"x-swap": "known", "rsc": "1"}},
	"a route made of a cache":                             {path: "/api/number", differs: []string{"Vary"}},
	"a page that isn't found":                             {path: "/nothing"},
}

var pagesNextjsRequests = map[string]request{
	"the front page":                      {path: "/?a=1", differs: staticPageDiffers},
	"the front page's data":               {path: "/_next/data/BUILD/index.json", headers: data, differs: []string{"Content-Type", "X-Powered-By", "body"}},
	"that page's data":                    {path: "/_next/data/BUILD/index/index.json", headers: data, differs: []string{"X-Proxy-Saw", "Content-Type", "X-Powered-By", "body"}},
	"data nothing serves":                 {path: "/_next/data/BUILD/nothing.json", headers: data},
	"a page in a folder's data":           {path: "/_next/data/BUILD/guides.json", headers: data, differs: []string{"Content-Type", "X-Powered-By", "body"}},
	"a page in a folder":                  {path: "/guides", differs: staticPageDiffers},
	"a page named like the front page":    {path: "/index", differs: staticPageDiffers},
	"a page rendered on request":          {path: "/live?a=1"},
	"a page rendered on request's data":   {path: "/_next/data/BUILD/live.json?a=1", headers: data, differs: []string{"X-Nextjs-Matched-Path"}},
	"the api front route":                 {path: "/api"},
	"an edge route in a folder":           {path: "/api/edge"},
	"an edge route sent a body":           {method: "POST", path: "/api/edge", body: "hello"},
	"a page a rewrite leads to":           {path: "/start", differs: staticPageDiffers},
	"that page's data behind the rewrite": {path: "/_next/data/BUILD/start.json", headers: data, differs: []string{"Content-Type", "X-Powered-By", "body"}},
	"a dynamic page a rewrite leads to":   {path: "/article/a/b", differs: staticPageDiffers},
	"a dynamic page's data behind it":     {path: "/_next/data/BUILD/article/a/b.json", headers: data, differs: []string{"Content-Type", "X-Powered-By", "body"}},
	"a dynamic page's data":               {path: "/_next/data/BUILD/detail/a/b.json", headers: data, differs: []string{"Content-Type", "X-Powered-By", "body"}},
	"a page nothing serves":               {path: "/nothing", differs: staticPageDiffers},
	"the front page without its body":     {method: "HEAD", path: "/", differs: staticPageDiffers},
}

var staticPageDiffers = []string{"Accept-Ranges", "Cache-Control", "X-Powered-By"}

func serveNextjsApp(t *testing.T, app, config string) (reference, ours, buildID string) {
	t.Helper()
	appDir, functionDir, function := buildNextjsApp(t, app, config)
	id, err := os.ReadFile(filepath.Join(appDir, ".next", "BUILD_ID"))
	if err != nil {
		t.Fatal(err)
	}
	ours = serveFunction(t, appDir, functionDir, function, newStorage(t, appDir))
	return serveWithNextjs(t, appDir), ours, string(id)
}

func newStorage(t *testing.T, appDir string) string {
	t.Helper()
	storage := t.TempDir()
	for _, dir := range []string{"static", "cache"} {
		from := filepath.Join(dotocel.Output(appDir, "api"), dir)
		if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := os.CopyFS(filepath.Join(storage, "release", dir), os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	return storage
}

func buildNextjsApp(t *testing.T, app, config string) (appDir, functionDir string, function buildoutput.Function) {
	t.Helper()
	var counted atomic.Int64
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/count" {
			fmt.Fprintf(w, "number %d", counted.Add(1))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "elsewhere %s %s %s", r.Method, r.URL, raw)
	}))
	t.Cleanup(elsewhere.Close)
	t.Setenv("ELSEWHERE", elsewhere.URL)
	t.Setenv("NEXTJS_TEST_CONFIG", config)

	appDir = installNextjsApp(t, app)
	functionDir, function, log, err := buildIn(t, appDir, Nextjs())
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	return appDir, functionDir, function
}

func compareAnswers(t *testing.T, requests map[string]request, reference, ours, buildID string) {
	t.Helper()
	for _, name := range slices.Sorted(maps.Keys(requests)) {
		t.Run(name, func(t *testing.T) {
			req := requests[name]
			req.path = strings.Replace(req.path, "BUILD", buildID, 1)
			want := send(t, reference, req)
			dropBrowserLifetime(want)
			if checked := want.headers["Location"]; len(checked) == 1 && strings.Contains(checked[0], "_rsc") {
				req.path = checked[0]
				want = send(t, reference, req)
				dropBrowserLifetime(want)
			}
			wantSameResponse(t, send(t, ours, req), want, req.differs)
		})
	}
}

func submitAction(t *testing.T, address string) response {
	t.Helper()
	page := send(t, address, request{path: "/action"}).body
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	for _, field := range regexp.MustCompile(`name="(\$ACTION[^"]*)"(?: value="([^"]*)")?`).FindAllStringSubmatch(page, -1) {
		form.WriteField(field[1], html.UnescapeString(field[2]))
	}
	form.WriteField("name", "ocel")
	form.Close()
	return send(t, address, request{method: "POST", path: "/action", body: body.String(), headers: map[string]string{"content-type": form.FormDataContentType()}})
}

func wantStreamed(t *testing.T, address string) {
	t.Helper()
	res, err := http.Get("http://" + address + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	started := time.Now()
	seen := make([]byte, 0, 1<<16)
	var waitingAt, slowAt time.Duration
	for {
		chunk := make([]byte, 4096)
		n, err := res.Body.Read(chunk)
		seen = append(seen, chunk[:n]...)
		if waitingAt == 0 && bytes.Contains(seen, []byte("waiting")) {
			waitingAt = time.Since(started)
		}
		if slowAt == 0 && bytes.Contains(seen, []byte("slow part")) {
			slowAt = time.Since(started)
		}
		if err != nil {
			break
		}
	}
	if slowAt-waitingAt < 500*time.Millisecond {
		t.Errorf("the fallback came at %s and the slow part at %s, want them a second apart", waitingAt, slowAt)
	}
}

func wantFailure(t *testing.T, err error, message, hint string) {
	t.Helper()
	var failed *failure.Error
	if !errors.As(err, &failed) {
		t.Fatalf("got %v, want %q", err, message)
	}
	if failed.Message != message || failed.Hint != hint {
		t.Errorf("got %q (%s), want %q (%s)", failed.Message, failed.Hint, message, hint)
	}
}

func installNextjsApp(t *testing.T, app string) string {
	t.Helper()
	if dir := os.Getenv("OCEL_TEST_INSTALLED_APPS"); dir != "" {
		return filepath.Join(dir, app)
	}
	dir := filepath.Join(t.TempDir(), app)
	tracked := exec.Command("git", "ls-files", "--cached", "--others", "--exclude-standard")
	tracked.Dir = filepath.Join("../../../../tests/apps", app)
	listed, err := tracked.Output()
	if err != nil {
		t.Fatal(err)
	}
	for path := range strings.Lines(string(listed)) {
		path = strings.TrimSuffix(path, "\n")
		content, err := os.ReadFile(filepath.Join(tracked.Dir, path))
		if err != nil {
			t.Fatal(err)
		}
		if err := writeFile(filepath.Join(dir, path), content); err != nil {
			t.Fatal(err)
		}
	}
	install := exec.Command("npm", "ci", "--prefer-offline", "--no-audit", "--no-fund")
	install.Dir = dir
	if out, err := install.CombinedOutput(); err != nil {
		t.Fatalf("npm ci: %v\n%s", err, out)
	}
	return dir
}

func serveWithNextjs(t *testing.T, appDir string) string {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(appDir, ".next", "cache", "images")); err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(unusedAddress(t))
	cmd := exec.Command("node", "node_modules/next/dist/bin/next", "start", "--port", port, "--hostname", "localhost")
	cmd.Dir = appDir
	return serve(t, cmd, net.JoinHostPort("localhost", port))
}

func serveFunction(t *testing.T, appDir, functionDir string, function buildoutput.Function, storage string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "function")
	if err := os.CopyFS(root, os.DirFS(functionDir)); err != nil {
		t.Fatal(err)
	}
	if err := function.CreateLinks(root); err != nil {
		t.Fatal(err)
	}
	address := unusedAddress(t)
	start := fmt.Sprintf(`import { start } from "./start.mjs"; await start({ root: import.meta.dirname, entrypoint: %q, workingDirectory: %q, address: %q });`,
		function.Handler, function.WorkingDirectory, address)
	for name, content := range map[string]string{"start.mjs": node.Start, "run.mjs": start} {
		if err := writeFile(filepath.Join(root, name), []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("node", filepath.Join(root, "run.mjs"))
	cmd.Env = append(os.Environ(), "OCEL_STORAGE_DIR="+storage, "NODE_ENV=production", "NODE_PATH="+filepath.Join(appDir, "node_modules"))
	return serve(t, cmd, address)
}

func unusedAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

func serve(t *testing.T, cmd *exec.Cmd, address string) string {
	t.Helper()
	log := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Logf("%s printed:\n%s", strings.Join(cmd.Args, " "), log)
		}
	})
	for range 200 {
		if conn, err := net.Dial("tcp", address); err == nil {
			conn.Close()
			return address
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s never listened", strings.Join(cmd.Args, " "))
	return ""
}

func send(t *testing.T, address string, r request) response {
	t.Helper()
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))

	method := r.method
	if method == "" {
		method = "GET"
	}
	fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: localhost:%s\r\nConnection: close\r\n", method, r.path, address[strings.LastIndex(address, ":")+1:])
	for name, value := range r.headers {
		fmt.Fprintf(conn, "%s: %s\r\n", name, value)
	}
	if r.body != "" {
		fmt.Fprintf(conn, "Content-Length: %d\r\n", len(r.body))
	}
	fmt.Fprintf(conn, "\r\n%s", r.body)
	return readResponse(t, conn, method)
}

func readResponse(t *testing.T, conn io.Reader, method string) response {
	t.Helper()
	res, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: method})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	headers := map[string][]string{}
	for name, values := range res.Header {
		if slices.Contains(notCompared, name) {
			continue
		}
		for _, value := range values {
			if value = strings.TrimSuffix(strings.TrimSuffix(value, "Accept-Encoding"), ", "); value != "" {
				headers[name] = append(headers[name], changesEveryTime.ReplaceAllString(value, "…"))
			}
		}
	}
	return response{status: res.StatusCode, headers: headers, body: changesEveryTime.ReplaceAllString(string(raw), "…")}
}

var nextjsLifetime = regexp.MustCompile(`^s-maxage=\d+(, stale-while-revalidate(=\d+)?)?$`)

func dropBrowserLifetime(r response) {
	if kept := r.headers["Cache-Control"]; len(kept) == 1 && nextjsLifetime.MatchString(kept[0]) {
		r.headers["Cache-Control"] = []string{"public, max-age=0, must-revalidate"}
	}
}

func wantSameResponse(t *testing.T, got, want response, differs []string) {
	t.Helper()
	for _, name := range differs {
		delete(got.headers, name)
		delete(want.headers, name)
	}
	if slices.Contains(differs, "body") {
		got.body = want.body
	}
	if got.status != want.status {
		t.Errorf("status %d, want %d", got.status, want.status)
	}
	for _, name := range slices.Sorted(maps.Keys(want.headers)) {
		if !slices.Equal(slices.Compact(got.headers[name]), slices.Compact(want.headers[name])) {
			t.Errorf("%s: %q, want %q", name, got.headers[name], want.headers[name])
		}
	}
	for _, name := range slices.Sorted(maps.Keys(got.headers)) {
		if _, ok := want.headers[name]; !ok {
			t.Errorf("%s: %q, want none", name, got.headers[name])
		}
	}
	if got.body != want.body {
		at := 0
		for at < min(len(got.body), len(want.body)) && got.body[at] == want.body[at] {
			at++
		}
		t.Errorf("body differs at byte %d\n%s\nwant\n%s", at, excerpt(got.body, at), excerpt(want.body, at))
	}
}

func excerpt(body string, at int) string {
	return body[max(at-100, 0):min(at+300, len(body))]
}

func TestExternals_NextjsFiles(t *testing.T) {
	t.Run("Next keeps shared route assets and JavaScript packages while npm replaces native bindings", func(t *testing.T) {
		root := writeFiles(t, files{
			"node_modules/driver/package.json":         `{"name":"driver","version":"1.0.0","dependencies":{"binding-loader":"2.0.0","shared":"3.0.0"}}`,
			"node_modules/binding-loader/package.json": `{"name":"binding-loader","version":"2.0.0"}`,
		})
		paths := func(names ...string) []string {
			for i, name := range names {
				names[i] = filepath.Join(root, name)
			}
			return names
		}
		assets := paths(".next/server/route.js", "node_modules/shared/index.js", "node_modules/pino/index.js", "template.txt")
		host := paths("node_modules/driver/index.js", "node_modules/driver/node_modules/nested/host.node",
			"node_modules/binding-loader/index.js", "node_modules/binding-loader/host.node")
		packages := externals{"driver": "1.0.0"}
		got, err := packages.nextjsFiles(slices.Concat(assets, host))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, assets) || !maps.Equal(packages, externals{"driver": "1.0.0", "binding-loader": "2.0.0"}) {
			t.Fatalf("files %v, packages %v", got, packages)
		}
	})
	t.Run("Next installs the portable loader when its only traced binding is for macOS", func(t *testing.T) {
		root := writeFiles(t, files{
			"node_modules/driver/package.json":               `{"name":"driver","version":"1.0.0","optionalDependencies":{"@driver/darwin-arm64":"1","@driver/linux-arm64":"1"}}`,
			"node_modules/@driver/darwin-arm64/package.json": `{"name":"@driver/darwin-arm64","version":"1.0.0","os":"darwin","cpu":"arm64"}`,
		})
		asset := filepath.Join(root, ".next/server/route.js")
		alias := filepath.Join(root, ".next/node_modules/driver-eac049687f4bdb22")
		if err := os.MkdirAll(filepath.Dir(alias), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("..", "..", "node_modules", "driver"), alias); err != nil {
			t.Fatal(err)
		}
		packages := externals{}
		got, err := packages.nextjsFiles([]string{
			filepath.Join(root, "node_modules/@driver/darwin-arm64/binding.node"),
			asset, alias,
			filepath.Join(root, "node_modules/driver/index.js"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []string{asset, alias}) || !maps.Equal(packages, externals{"driver": "1.0.0"}) {
			t.Fatalf("files %v, packages %v", got, packages)
		}
	})
	t.Run("Next reports an incompatible native binding with no traced loader", func(t *testing.T) {
		root := writeFiles(t, files{
			"node_modules/host/package.json": `{"name":"host","version":"1.0.0","cpu":"x64"}`,
		})
		_, err := (externals{}).nextjsFiles([]string{filepath.Join(root, "node_modules/host/binding.node")})
		var f *failure.Error
		if !errors.As(err, &f) || f.Code != failure.NativeModuleIncompatible || !strings.Contains(f.Hint, "ocel.external") {
			t.Fatalf("got %v, want an external package hint", err)
		}
	})
	t.Run("Next drops incompatible packages and keeps shared optional dependencies", func(t *testing.T) {
		root := writeFiles(t, files{
			"node_modules/sharp/package.json":          `{"name":"sharp","version":"0.35.6","optionalDependencies":{"shared":"1","@vendor/binary":"1"}}`,
			"node_modules/@vendor/binary/package.json": `{"os":["linux"],"cpu":["x64"]}`,
			"node_modules/libvips/package.json":        `{"os":"darwin","cpu":["arm64"]}`,
			"node_modules/worker/package.json":         `{"os":["linux"],"cpu":["arm64"],"libc":["musl"]}`,
			"node_modules/shared/package.json":         `{"os":["!win32"],"cpu":["arm64","x64"],"libc":"glibc"}`,
			"node_modules/unrelated/package.json":      `{"os":["any"],"cpu":["arm64","!arm64"]}`,
		})
		shared := filepath.Join(root, "node_modules/shared/index.js")
		asset := filepath.Join(root, "node_modules/portable/template.txt")
		packages := externals{}
		got, err := packages.nextjsFiles([]string{
			filepath.Join(root, "node_modules/@vendor/binary/lib/sharp.node"),
			filepath.Join(root, "node_modules/libvips/lib/libvips.dylib"),
			filepath.Join(root, "node_modules/worker/bin/start"),
			filepath.Join(root, "node_modules/unrelated/index.js"),
			filepath.Join(root, "node_modules/sharp/lib/index.js"),
			shared, asset,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []string{shared, asset}) || !maps.Equal(packages, externals{"sharp": "0.35.6"}) {
			t.Fatalf("files %v, packages %v", got, packages)
		}
	})
}

func TestWriteNextjs(t *testing.T) {
	for _, target := range []string{"node_modules/.pnpm/driver@1.2.3/node_modules/driver", "apps/web/node_modules/driver"} {
		t.Run("a Turbopack alias resolves after npm replaces "+target, func(t *testing.T) {
			const route = "apps/web/.next/server/route.js"
			const alias = "apps/web/.next/node_modules/driver-eac049687f4bdb22"
			const shared = "apps/web/.next/node_modules/shared-f57d05cedf6c2222"
			root := writeFiles(t, files{
				target + "/package.json":   `{"name":"driver","version":"1.2.3"}`,
				target + "/index.js":       `throw Error("host loader")`,
				route:                      `console.log(require("driver-eac049687f4bdb22"), require("shared-f57d05cedf6c2222"))`,
				"packages/shared/index.js": `module.exports = "shared"`,
			})
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, alias)), 0o755); err != nil {
				t.Fatal(err)
			}
			for link, dest := range map[string]string{alias: target, shared: "packages/shared"} {
				rel, err := filepath.Rel(filepath.Dir(link), dest)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(rel, filepath.Join(root, link)); err != nil {
					t.Fatal(err)
				}
			}
			external := externals{"driver": "1.2.3"}
			paths, err := external.nextjsFiles([]string{
				filepath.Join(root, route), filepath.Join(root, alias), filepath.Join(root, target, "index.js"),
				filepath.Join(root, shared), filepath.Join(root, "packages/shared/index.js"),
			})
			if err != nil {
				t.Fatal(err)
			}
			in := build.Input{
				AppDir:      filepath.Join(root, "apps/web"),
				FunctionDir: writeFiles(t, files{"node_modules/driver/index.js": `module.exports = "arm64"`}),
			}
			out, err := writeNextjs(in, nextjsBuild{Root: root, Files: paths, RuntimeDir: "apps/web/.next"}, external)
			if err != nil {
				t.Fatal(err)
			}
			out.Function.Handler = route
			if got := runHandler(t, in.FunctionDir, out.Function); got != "arm64 shared" {
				t.Error(got)
			}
		})
	}
}
