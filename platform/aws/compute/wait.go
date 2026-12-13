package compute

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/tracing"
)

const (
	PollInterval = 500 * time.Millisecond

	roleTimeout       = 30 * time.Second
	switchoverTimeout = 20 * time.Second
	answersToTrust    = 3
)

func RetryUntilRoleIsReady(ctx context.Context, create func() error) error {
	for deadline := time.Now().Add(roleTimeout); ; {
		err := create()
		if err == nil || !strings.Contains(err.Error(), "cannot be assumed") || time.Now().After(deadline) {
			return err
		}
		if err := Sleep(ctx, PollInterval); err != nil {
			return err
		}
	}
}

func AwaitSwitchover(ctx context.Context, url string, isNewRelease func(http.Header) bool) (err error) {
	ctx, end := progress.Start(ctx, "waiting for the URL to serve it")
	defer end(&err)
	answers := 0
	for deadline := time.Now().Add(switchoverTimeout); time.Now().Before(deadline); {
		header, err := head(ctx, url)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && isNewRelease(header) {
			if answers++; answers == answersToTrust {
				return nil
			}
			continue
		}
		answers = 0
		if err := Sleep(ctx, PollInterval); err != nil {
			return err
		}
	}
	return nil
}

func head(ctx context.Context, url string) (http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, url+"/", nil)
	if err != nil {
		return nil, err
	}
	request.Close = true
	response, err := tracing.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	return response.Header, response.Body.Close()
}

func Sleep(ctx context.Context, duration time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(duration):
		return nil
	}
}
