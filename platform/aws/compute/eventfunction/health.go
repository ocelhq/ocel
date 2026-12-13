package eventfunction

import (
	"context"
	"encoding/base64"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"

	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const checkRequest = `{"version":"2.0","rawPath":"/","rawQueryString":"","headers":{"host":"localhost","user-agent":"ocel-health-check"},"requestContext":{"http":{"method":"GET","path":"/"}},"isBase64Encoded":false}`

func (f *Functions) checkHealth(ctx context.Context, app provider.AppID, version string) error {
	f.report("Checking that " + app.Name + " starts")
	name := naming.Function(app)
	answer, err := f.client.Invoke(ctx, &lambda.InvokeInput{FunctionName: &name, Qualifier: &version, Payload: []byte(checkRequest), LogType: types.LogTypeTail})
	if err != nil {
		return apierror.Wrap(err, "reach the new release of %s", app.Name)
	}
	if answer.FunctionError == nil {
		return nil
	}

	failure := provider.Errorf(provider.Unhealthy, "%s doesn't start", app.Name)
	failure.Hint = "the release that was live still is"
	if lines := lastRunOfTheApp(aws.ToString(answer.LogResult)); lines != "" {
		failure.Message += ":\n" + lines
	}
	return failure
}

var platformLine = regexp.MustCompile(`^(START|END|REPORT|INIT_START|INIT_REPORT)\b`)

func lastRunOfTheApp(encodedLog string) string {
	log, err := base64.StdEncoding.DecodeString(encodedLog)
	if err != nil {
		return ""
	}
	var run []string
	startsNewRun := true
	for line := range strings.Lines(string(log)) {
		if platformLine.MatchString(line) {
			startsNewRun = true
			continue
		}
		if line = strings.TrimRight(line, "\n"); line == "" {
			continue
		}
		if startsNewRun {
			run, startsNewRun = nil, false
		}
		run = append(run, line)
	}
	return strings.Join(run, "\n")
}
