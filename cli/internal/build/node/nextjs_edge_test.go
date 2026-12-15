package node

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/dotocel"
	"github.com/ocelhq/ocel/pkg/buildoutput"
)

func TestNextjs_edge(t *testing.T) {
	t.Run("says what an edge may keep", func(t *testing.T) {
		appDir, functionDir, function := buildNextjsApp(t, "nextjs", "{}")
		output, err := buildoutput.Read(dotocel.Output(appDir, "api"))
		if err != nil {
			t.Fatal(err)
		}
		edge := output.Edge
		if want := []string{"/_next/static/"}; !reflect.DeepEqual(edge.Immutable, want) {
			t.Errorf("immutable is %q, want %q", edge.Immutable, want)
		}
		want := []string{
			"/", "/404", "/500", "/_next/data/*/legacy/*", "/_next/image", "/blog/*", "/cached/pages/*", "/closed/*", "/feed", "/files/**", "/icon.svg", "/legacy", "/legacy/*", "/photo.png", "/photos", "/plain.html", "/robots.txt", "/sitemap.xml", "/tagged",
		}
		if !reflect.DeepEqual(edge.Shared, want) {
			t.Errorf("shared is %q, want %q", edge.Shared, want)
		}
		var conditional int
		for _, rule := range edge.Never {
			if len(rule.Has)+len(rule.Missing) > 0 {
				conditional++
			}
		}
		if len(edge.Never) != 7 || conditional != 3 {
			t.Errorf("never is %+v, want the proxy's 5 matchers and 2 conditional rules", edge.Never)
		}

		const recheck = "public, max-age=0, must-revalidate"
		ours := serveFunction(t, appDir, functionDir, function, newStorage(t, appDir))
		for path, want := range map[string]string{
			"/blog/hello":     "public, max-age=0, s-maxage=3",
			"/tagged":         "public, max-age=0, s-maxage=31536000",
			"/cached/pages/a": "public, max-age=0, s-maxage=3",
			"/robots.txt":     "public, max-age=0, s-maxage=31536000",
			"/legacy/one":     recheck,
			"/stream":         "",
		} {
			t.Run(path, func(t *testing.T) {
				request, _ := http.NewRequest(http.MethodGet, "http://"+ours+path, nil)
				request.Header.Set("x-ocel-shared", "1")
				response, err := http.DefaultClient.Do(request)
				if err != nil {
					t.Fatal(err)
				}
				_ = response.Body.Close()
				kept, tags := response.Header.Get("cache-control"), response.Header.Get("cache-tag")
				if !strings.Contains(kept, want) {
					t.Errorf("cache-control is %q, want %q", kept, want)
				}
				if isKept := want != "" && want != recheck; isKept != (tags != "") {
					t.Errorf("cache-tag is %q", tags)
				}
			})
		}
	})
}
