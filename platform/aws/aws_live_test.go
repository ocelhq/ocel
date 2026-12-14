//go:build aws

package aws

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/ocelhq/ocel/pkg/buildoutput/buildoutputtest"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/conformance"
	"github.com/ocelhq/ocel/platform/aws/awstest"
)

func TestConformance(t *testing.T) {
	awstest.DeleteBucketIfCreatedHere(t)
	for _, preference := range []preference{preferWeb, preferEvent} {
		t.Run(string(preference), func(t *testing.T) {
			t.Setenv(preferenceVariable, string(preference))
			started := time.Now()
			p, err := Open(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}

			app := provider.AppID{
				Project: provider.ProjectID{Name: fmt.Sprintf("test-%s-%d", preference, time.Now().Unix()), Environment: "production"},
				Name:    "web",
			}
			t.Cleanup(func() {
				if err := p.DestroyApp(context.Background(), app); err != nil {
					t.Error(err)
				}
			})
			conformance.Run(t, conformance.Subject{
				Context: t.Context(),
				Shared:  []string{"aws:s3:Bucket"},
				Observe: func(e progress.Event) {
					t.Logf("%5.1fs %s%s", time.Since(started).Seconds(), e.Text, e.Resource)
				},
				Provider: p,
				App:      app,
				Compute:  provider.Serverless,
				BuildThat: func(t *testing.T, responds string) string {
					return buildoutputtest.Write(t, fmt.Sprintf(`module.exports = (request, response) => response.end(%q)`, responds))
				},
				BuildThatReads: func(t *testing.T, variable string) string {
					return buildoutputtest.Write(t, fmt.Sprintf(`module.exports = (request, response) => response.end(process.env[%q])`, variable))
				},
				BrokenBuild: func(t *testing.T) string {
					return buildoutputtest.Write(t, `throw new Error("the database is missing")`)
				},
				Get: get,
			})
		})
	}
}

func get(t *testing.T, url string) string {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		return response.Status
	}
	return string(body)
}
