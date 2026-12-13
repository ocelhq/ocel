//go:build aws

package aws

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/ocelhq/ocel/pkg/buildoutput/buildoutputtest"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/conformance"
	"github.com/ocelhq/ocel/platform/aws/account"
)

func TestConformance(t *testing.T) {
	deleteBucketIfCreatedHere(t)
	for _, preference := range []preference{preferWeb, preferEvent} {
		t.Run(string(preference), func(t *testing.T) {
			t.Setenv(preferenceVariable, string(preference))
			started := time.Now()
			ctx := progress.WithObserver(t.Context(), func(e progress.Event) {
				t.Logf("%5.1fs %s", time.Since(started).Seconds(), e.Text)
			})
			p, err := Open(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}

			app := provider.AppID{Name: fmt.Sprintf("test-%s-%d", preference, time.Now().Unix()), Environment: "production"}
			t.Cleanup(func() {
				if err := p.DeleteApp(context.Background(), app); err != nil {
					t.Error(err)
				}
			})
			conformance.Run(t, conformance.Subject{
				Context:  ctx,
				Provider: p,
				App:      app,
				BuildThat: func(t *testing.T, responds string) string {
					return buildoutputtest.Write(t, fmt.Sprintf(`module.exports = (request, response) => response.end(%q)`, responds))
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

func deleteBucketIfCreatedHere(t *testing.T) {
	t.Helper()
	a, err := account.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	client, bucket := s3.NewFromConfig(a.Config), a.Bucket().Name
	if _, err := client.HeadBucket(t.Context(), &s3.HeadBucketInput{Bucket: &bucket}); err == nil {
		return
	}
	t.Cleanup(func() {
		if _, err := client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: &bucket}); err != nil {
			t.Error(err)
		}
	})
}
