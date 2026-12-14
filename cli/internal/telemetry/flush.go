package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/pkg/tracing"
	"github.com/ocelhq/ocel/pkg/version"
)

const (
	FlushCommand = "flush-telemetry"

	flushTimeout = 3 * time.Second
)

type batch struct {
	CreatedAt string            `json:"created_at"`
	Events    []json.RawMessage `json:"batch"`
}

func startFlush() {
	executable, err := os.Executable()
	if err != nil {
		return
	}
	_ = process.StartDetached(executable, FlushCommand)
}

func Flush(ctx context.Context) {
	if currentMode() != on {
		return
	}
	spool, err := openSpool()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	_ = spool.flush(ctx)
}

func (s spool) flush(ctx context.Context) error {
	if !s.hasEvents() {
		return nil
	}
	unlock, locked, err := s.lockSending()
	if err != nil || !locked {
		return err
	}
	defer unlock()
	events, err := s.read()
	if err != nil || len(events) == 0 {
		return err
	}
	if err := send(ctx, events); err != nil {
		return err
	}
	return s.remove(events)
}

func send(ctx context.Context, events []json.RawMessage) error {
	now := time.Now().UTC().Format(timeFormat)
	body, err := json.Marshal(batch{CreatedAt: now, Events: events})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(Host, "/")+"/i/v1/analytics/events", bytes.NewReader(body))
	if err != nil {
		return err
	}
	for name, value := range map[string]string{
		"Authorization":             "Bearer " + Key,
		"Content-Type":              "application/json",
		"User-Agent":                "ocel/" + version.String(),
		"PostHog-Sdk-Info":          "ocel/" + version.String(),
		"PostHog-Request-Id":        uuid.NewString(),
		"PostHog-Attempt":           "1",
		"PostHog-Request-Timestamp": now,
	} {
		request.Header.Set(name, value)
	}
	response, err := tracing.RoundTrip(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("send usage data: status %d", response.StatusCode)
	}
	return nil
}
