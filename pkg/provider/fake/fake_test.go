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
