package fake_test

import (
	"testing"

	"github.com/ocelhq/ocel/pkg/buildoutput/buildoutputtest"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/conformance"
	"github.com/ocelhq/ocel/pkg/provider/fake"
)

func TestConformance(t *testing.T) {
	p := fake.New()
	conformance.Run(t, conformance.Subject{
		Context:        t.Context(),
		Provider:       p,
		App:            provider.AppID{Project: provider.ProjectID{Name: "shop", Environment: "production"}, Name: "web"},
		Compute:        provider.Serverless,
		BuildThat:      func(t *testing.T, responds string) string { return buildoutputtest.Write(t, responds) },
		BuildThatReads: func(t *testing.T, variable string) string { return buildoutputtest.Write(t, "${"+variable+"}") },
		BrokenBuild:    func(t *testing.T) string { return buildoutputtest.Write(t, fake.BrokenHandler) },
		Get: func(t *testing.T, url string) string {
			response, ok := p.Get(url)
			if !ok {
				t.Errorf("nothing is live at %s", url)
			}
			return response
		},
	})
}

func TestProvider_CreateRelease(t *testing.T) {
	t.Run("a release on other domains leaves the live one serving", func(t *testing.T) {
		p := fake.New()
		app := provider.AppID{Project: provider.ProjectID{Name: "shop", Environment: "production"}, Name: "web"}
		build := func(response string, domains ...string) provider.Release {
			release, err := p.CreateRelease(t.Context(), provider.Build{App: app, Compute: provider.Serverless, Dir: buildoutputtest.Write(t, response), Domains: domains})
			if err != nil {
				t.Fatal(err)
			}
			return release
		}
		live, err := p.Promote(t.Context(), build("first", "example.com"))
		if err != nil {
			t.Fatal(err)
		}
		build("second", "shop.example.com")
		if got, ok := p.Get(live); !ok || got != "first" {
			t.Errorf("%s answered %q, %v; want the live release", live, got, ok)
		}
	})
}
