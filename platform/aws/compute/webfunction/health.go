package webfunction

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/tracing"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	checkEndpointPrefix = "check-"
	abandonedAfter      = 15 * time.Minute

	errorTypeHeader = "Lambda-Web-Error-Type"
	logStreamHeader = "Lambda-Web-Logstream"
	startTimeout    = "Runtime.InitTimeout"

	healthTimeout = time.Minute
	logsTimeout   = 45 * time.Second
	logLines      = 20
)

func newCheckEndpoint() string {
	return checkEndpointPrefix + strings.ToLower(rand.Text()[:8])
}

func (f *Functions) checkHealth(ctx context.Context, p compute.Package, revision, endpoint string) (err error) {
	ctx, end := progress.Start(ctx, "health check")
	defer end(&err)
	app := p.Build.App
	name := naming.Function(app)
	if err := f.deleteAbandonedChecks(ctx, name); err != nil {
		return err
	}
	url, err := f.awaitEndpoint(ctx, name, endpoint)
	if err != nil {
		return err
	}

	started := time.Now()
	for {
		response, err := f.signedRequest(ctx, url, time.Duration(p.Timeout()+5)*time.Second)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			errorType := response.Header.Get(errorTypeHeader)
			switch {
			case appAnswered(response):
				return nil
			case appFailed(errorType):
				return f.unhealthy(ctx, app, revision, errorType, started)
			}
			err = fmt.Errorf("AWS answered %s %s", response.Status, errorType)
		}
		if time.Since(started) > healthTimeout {
			return failure.New(failure.PlatformUnavailable, "can't reach the new release of %s", app).WithHint("try again in a minute").WithCause(err)
		}
		if err := compute.Sleep(ctx, compute.PollInterval); err != nil {
			return err
		}
	}
}

func appAnswered(response *http.Response) bool {
	fromApp := response.StatusCode != http.StatusForbidden || response.Header.Get(logStreamHeader) != ""
	return fromApp && response.Header.Get(errorTypeHeader) == ""
}

func appFailed(errorType string) bool {
	return strings.HasPrefix(errorType, "Application.") || strings.HasPrefix(errorType, "Runtime.")
}

func (f *Functions) deleteAbandonedChecks(ctx context.Context, name string) error {
	endpoints, err := f.listEndpoints(ctx, name)
	if err != nil {
		return err
	}
	for _, endpoint := range endpoints {
		found := aws.ToString(endpoint.EndpointName)
		if strings.HasPrefix(found, checkEndpointPrefix) && time.Since(aws.ToTime(endpoint.CreatedAt)) > abandonedAfter {
			if err := f.deleteEndpoint(ctx, name, found); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f *Functions) unhealthy(ctx context.Context, app provider.AppID, revision, errorType string, since time.Time) error {
	reason := "doesn't start"
	if errorType == startTimeout {
		reason = "didn't listen for requests within 10 seconds"
	}
	unhealthy := failure.New(failure.AppUnhealthy, "%s %s", app, reason)

	progress.Update(ctx, "reading logs")
	group := f.LogGroups(app)[0]
	for deadline := time.Now().Add(logsTimeout); time.Now().Before(deadline); {
		if lines := f.readLogs(ctx, group, revision, since); len(lines) > 0 {
			return unhealthy.WithHint("the release didn't go live; fix the error above").WithOutput(strings.Join(lines, "\n"))
		}
		if err := compute.Sleep(ctx, compute.PollInterval); err != nil {
			return err
		}
	}
	return unhealthy.WithHint("the release didn't go live; its logs are in %s", group)
}

func (f *Functions) readLogs(ctx context.Context, group, revision string, since time.Time) []string {
	var lines []string
	var instance string
	pages := cloudwatchlogs.NewFilterLogEventsPaginator(f.logs.Client, &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName: &group,
		StartTime:    aws.Int64(since.Add(-time.Minute).UnixMilli()),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil
		}
		for _, event := range page.Events {
			stream, line := aws.ToString(event.LogStreamName), appLine(aws.ToString(event.Message))
			if line == "" || !strings.Contains(stream, "["+revision+"]") {
				continue
			}
			if instance == "" {
				instance = stream
			}
			if stream == instance {
				lines = append(lines, line)
			}
		}
	}
	return lines[max(0, len(lines)-logLines):]
}

func (f *Functions) signedRequest(ctx context.Context, url string, timeout time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/", nil)
	if err != nil {
		return nil, err
	}
	credentials, err := f.account.Config.Credentials.Retrieve(ctx)
	if err != nil {
		return nil, apierror.Wrap(err, "sign in to AWS")
	}
	sum := sha256.Sum256(nil)
	body := hex.EncodeToString(sum[:])
	request.Header.Set("X-Amz-Content-Sha256", body)
	if err := v4.NewSigner().SignHTTP(ctx, credentials, request, body, "lambda", f.account.Region, time.Now()); err != nil {
		return nil, err
	}
	response, err := tracing.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	return response, response.Body.Close()
}

func appLine(line string) string {
	var entry struct {
		Type    string          `json:"type"`
		Message json.RawMessage `json:"message"`
	}
	if json.Unmarshal([]byte(line), &entry) != nil {
		return strings.TrimRight(line, "\n")
	}
	if strings.HasPrefix(entry.Type, "platform.") {
		return ""
	}

	var text string
	var thrown struct {
		StackTrace []string `json:"stackTrace"`
	}
	switch {
	case json.Unmarshal(entry.Message, &text) == nil:
		return strings.TrimRight(text, "\n")
	case json.Unmarshal(entry.Message, &thrown) == nil && len(thrown.StackTrace) > 0:
		return strings.Join(thrown.StackTrace, "\n")
	default:
		return strings.TrimRight(line, "\n")
	}
}
