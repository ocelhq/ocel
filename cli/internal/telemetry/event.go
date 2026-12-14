package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ocelhq/ocel/pkg/tracing"
	"github.com/ocelhq/ocel/pkg/version"
)

const (
	sendTimeout = 2 * time.Second
	timeFormat  = "2006-01-02T15:04:05.000Z07:00"
)

type event struct {
	Name       string         `json:"event"`
	UUID       uuid.UUID      `json:"uuid"`
	DistinctID string         `json:"distinct_id"`
	Timestamp  string         `json:"timestamp"`
	Options    options        `json:"options"`
	Properties map[string]any `json:"properties"`
}

type options struct {
	ProcessPersonProfile bool `json:"process_person_profile"`
}

type batch struct {
	CreatedAt string  `json:"created_at"`
	Events    []event `json:"batch"`
}

func newEvent(installID string, properties map[string]any) event {
	return event{
		Name:       "command",
		UUID:       uuid.Must(uuid.NewV7()),
		DistinctID: installID,
		Timestamp:  time.Now().UTC().Format(timeFormat),
		Properties: properties,
	}
}

func (e event) String() string {
	raw, _ := json.Marshal(e)
	return string(raw)
}

func (e event) send(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	body, err := json.Marshal(batch{CreatedAt: e.Timestamp, Events: []event{e}})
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
		"PostHog-Request-Id":        e.UUID.String(),
		"PostHog-Attempt":           "1",
		"PostHog-Request-Timestamp": e.Timestamp,
	} {
		request.Header.Set(name, value)
	}
	response, err := tracing.RoundTrip(request)
	if err != nil {
		return err
	}
	return response.Body.Close()
}
