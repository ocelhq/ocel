package naming

import (
	"regexp"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/provider"
)

func app(project, name string) provider.AppID {
	return provider.AppID{Project: provider.ProjectID{Name: project, Environment: "production"}, Name: name}
}

func TestNames(t *testing.T) {
	t.Run("are readable", func(t *testing.T) {
		web := app("shop", "web")
		for got, want := range map[string]string{
			Function(web):                       "ocel-shop-production-web",
			Role(web, "us-east-1"):              "ocel-shop-production-web-us-east-1",
			RolePath(web, "us-east-1"):          "/ocel/us-east-1/shop/production/web/",
			UploadPrefix(web):                   "shop/production/web/",
			Bucket("123456789012", "us-east-1"): "ocel-123456789012-us-east-1",
		} {
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		}
	})
}

func TestRole(t *testing.T) {
	t.Run("different apps never share a name", func(t *testing.T) {
		long := strings.Repeat("a", 70)
		for _, pair := range [][2]provider.AppID{
			{app("shop", "web"), app("blog", "web")},
			{app(long, "web"), app(long, "api")},
			{app("a-production-b", "c"), app("a", "b-production-c")},
			{app("production", "web"), app("production-production", "web")},
		} {
			for _, name := range []func(provider.AppID) string{Function, func(a provider.AppID) string { return Role(a, "us-east-1") }} {
				one, other := name(pair[0]), name(pair[1])
				if one == other || len(one) > maxLength || len(other) > maxLength {
					t.Errorf("got %q and %q", one, other)
				}
			}
		}
	})
}

func TestRolePath(t *testing.T) {
	t.Run("says which app it is for", func(t *testing.T) {
		web := app("shop", "web")
		if got := AppOfRole(web.Project, RolePath(web, "us-east-1")); got != web {
			t.Errorf("got %+v", got)
		}
	})
}

func TestTags(t *testing.T) {
	t.Run("hold only what AWS accepts", func(t *testing.T) {
		accepted := regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]{1,256}$`)
		odd := provider.Repository{Name: "github.com/acme/shop", Directory: strings.Repeat("(web)", 100)}
		for _, tags := range []map[string]string{BucketTags(), Tags(app("shop", "web"), odd)} {
			if tags["ocel:version"] == "" {
				t.Errorf("%v does not say which ocel wrote it", tags)
			}
			for key, value := range tags {
				if !accepted.MatchString(value) {
					t.Errorf("%s = %q", key, value)
				}
			}
		}
	})
}

func TestRepositoryIn(t *testing.T) {
	t.Run("reads back the repository as it was written", func(t *testing.T) {
		for _, directory := range []string{".", "apps/web", "apps/(web)", "a+b", "a+28+b", "дом/[id]"} {
			want := provider.Repository{Name: "github.com/acme/shop", Directory: directory}
			if got := RepositoryIn(Tags(app("shop", "web"), want)); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		}
	})
}
