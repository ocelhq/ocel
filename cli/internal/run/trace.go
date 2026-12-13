package run

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/resource"
	sdk "go.opentelemetry.io/otel/sdk/trace"

	"github.com/ocelhq/ocel/pkg/version"
)

type recorder struct {
	log *log

	mu    sync.Mutex
	spans []sdk.ReadOnlySpan
}

func newTracerProvider(r *recorder) *sdk.TracerProvider {
	return sdk.NewTracerProvider(
		sdk.WithSampler(sdk.AlwaysSample()),
		sdk.WithSpanProcessor(r),
		sdk.WithResource(resource.NewSchemaless(attribute.String("service.name", "ocel"), attribute.String("service.version", version.String()))),
	)
}

func (r *recorder) OnStart(context.Context, sdk.ReadWriteSpan) {}

func (r *recorder) OnEnd(span sdk.ReadOnlySpan) {
	r.log.call(span)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.spans = append(r.spans, span)
}

func (r *recorder) Shutdown(context.Context) error   { return nil }
func (r *recorder) ForceFlush(context.Context) error { return nil }

type (
	otlpTrace struct {
		ResourceSpans []otlpResourceSpans `json:"resourceSpans"`
	}
	otlpResourceSpans struct {
		Resource   otlpResource     `json:"resource"`
		ScopeSpans []otlpScopeSpans `json:"scopeSpans"`
	}
	otlpResource struct {
		Attributes []otlpAttribute `json:"attributes"`
	}
	otlpScopeSpans struct {
		Scope otlpScope  `json:"scope"`
		Spans []otlpSpan `json:"spans"`
	}
	otlpScope struct {
		Name string `json:"name"`
	}
	otlpSpan struct {
		TraceID      string          `json:"traceId"`
		SpanID       string          `json:"spanId"`
		ParentSpanID string          `json:"parentSpanId,omitempty"`
		Name         string          `json:"name"`
		Kind         int             `json:"kind"`
		Start        string          `json:"startTimeUnixNano"`
		End          string          `json:"endTimeUnixNano"`
		Attributes   []otlpAttribute `json:"attributes,omitempty"`
		Status       otlpStatus      `json:"status"`
	}
	otlpStatus struct {
		Message string `json:"message,omitempty"`
		Code    int    `json:"code,omitempty"`
	}
	otlpAttribute struct {
		Key   string         `json:"key"`
		Value map[string]any `json:"value"`
	}
)

func (r *recorder) write(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.spans) == 0 {
		return nil
	}

	var scopes []otlpScopeSpans
	for _, span := range r.spans {
		name := span.InstrumentationScope().Name
		at := slices.IndexFunc(scopes, func(s otlpScopeSpans) bool { return s.Scope.Name == name })
		if at < 0 {
			at = len(scopes)
			scopes = append(scopes, otlpScopeSpans{Scope: otlpScope{Name: name}})
		}
		scopes[at].Spans = append(scopes[at].Spans, encodeSpan(span))
	}
	raw, err := json.Marshal(otlpTrace{ResourceSpans: []otlpResourceSpans{{
		Resource:   otlpResource{Attributes: encodeAttributes(r.spans[0].Resource().Attributes())},
		ScopeSpans: scopes,
	}}})
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func encodeSpan(span sdk.ReadOnlySpan) otlpSpan {
	encoded := otlpSpan{
		TraceID:    span.SpanContext().TraceID().String(),
		SpanID:     span.SpanContext().SpanID().String(),
		Name:       span.Name(),
		Kind:       int(span.SpanKind()),
		Start:      strconv.FormatInt(span.StartTime().UnixNano(), 10),
		End:        strconv.FormatInt(span.EndTime().UnixNano(), 10),
		Attributes: encodeAttributes(span.Attributes()),
		Status:     otlpStatus{Message: span.Status().Description, Code: encodeStatus(span.Status().Code)},
	}
	if span.Parent().HasSpanID() {
		encoded.ParentSpanID = span.Parent().SpanID().String()
	}
	return encoded
}

func encodeAttributes(attributes []attribute.KeyValue) []otlpAttribute {
	var encoded []otlpAttribute
	for _, found := range attributes {
		encoded = append(encoded, otlpAttribute{Key: string(found.Key), Value: encodeValue(found.Value)})
	}
	return encoded
}

func encodeValue(value attribute.Value) map[string]any {
	switch value.Type() {
	case attribute.BOOL:
		return map[string]any{"boolValue": value.AsBool()}
	case attribute.INT64:
		return map[string]any{"intValue": strconv.FormatInt(value.AsInt64(), 10)}
	case attribute.FLOAT64:
		return map[string]any{"doubleValue": value.AsFloat64()}
	default:
		return map[string]any{"stringValue": value.String()}
	}
}

func encodeStatus(code codes.Code) int {
	switch code {
	case codes.Ok:
		return 1
	case codes.Error:
		return 2
	default:
		return 0
	}
}
