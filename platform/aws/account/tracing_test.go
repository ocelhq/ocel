package account

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambdaweb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTraceCalls(t *testing.T) {
	t.Run("every AWS call is traced once per attempt", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
		defer server.Close()
		spans := tracetest.NewSpanRecorder()
		ctx, root := sdk.NewTracerProvider(sdk.WithSpanProcessor(spans)).Tracer("test").Start(t.Context(), "run")
		defer root.End()

		cfg := aws.Config{
			Region:         "us-east-1",
			BaseEndpoint:   &server.URL,
			Credentials:    credentials.NewStaticCredentialsProvider("id", "secret", ""),
			ServiceOptions: []func(string, any){traceCalls(ctx)},
		}
		for name, call := range map[string]func() error{
			"Lambda.ListFunctions":              func() error { _, err := lambda.NewFromConfig(cfg).ListFunctions(ctx, nil); return err },
			"Lambda Web.ListWebFunctions":       func() error { _, err := lambdaweb.NewFromConfig(cfg).ListWebFunctions(ctx, nil); return err },
			"IAM.ListRoles":                     func() error { _, err := iam.NewFromConfig(cfg).ListRoles(ctx, nil); return err },
			"S3.ListBuckets":                    func() error { _, err := s3.NewFromConfig(cfg).ListBuckets(ctx, nil); return err },
			"STS.GetCallerIdentity":             func() error { _, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, nil); return err },
			"CloudWatch Logs.DescribeLogGroups": func() error { _, err := cloudwatchlogs.NewFromConfig(cfg).DescribeLogGroups(ctx, nil); return err },
		} {
			t.Run(name, func(t *testing.T) {
				spans.Reset()
				if err := call(); err == nil {
					t.Fatal("the call was not refused")
				}
				var got []string
				for _, span := range spans.Ended() {
					got = append(got, span.Name())
				}
				if want := []string{"DoHTTPRequest", "Attempt", name}; !slices.Equal(got, want) {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	})
}
