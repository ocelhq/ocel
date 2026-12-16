package compute

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/tracing"
)

const (
	PollInterval = 500 * time.Millisecond

	ReleaseHeader = "Ocel-Release"
	EdgeHeader    = "Ocel-Edge"

	roleTimeout    = 30 * time.Second
	answersToTrust = 3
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

func AwaitSwitchover(ctx context.Context, url string, timeout time.Duration, isNewRelease func(http.Header) bool) (err error) {
	ctx, end := progress.Start(ctx, "switching over")
	defer end(&err)
	wait, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err = AwaitRelease(wait, url, isNewRelease)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil
	}
	return err
}

func AwaitRelease(ctx context.Context, url string, isNewRelease func(http.Header) bool) error {
	answers := 0
	for {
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
}

func head(ctx context.Context, url string) (http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, url+"/", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set(ReleaseHeader, "?")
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
