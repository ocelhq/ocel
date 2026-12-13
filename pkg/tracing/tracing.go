package tracing

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const scope = "ocel"

const (
	RPCService     = attribute.Key("rpc.service")
	RPCMethod      = attribute.Key("rpc.method")
	HTTPMethod     = attribute.Key("http.request.method")
	HTTPStatus     = attribute.Key("http.response.status_code")
	URL            = attribute.Key("url.full")
	ProcessCommand = attribute.Key("process.command_line")
	ProcessExit    = attribute.Key("process.exit.code")
)

func ProviderOf(ctx context.Context) trace.TracerProvider {
	return trace.SpanFromContext(ctx).TracerProvider()
}

func Start(ctx context.Context, name string, attributes ...attribute.KeyValue) (context.Context, trace.Span) {
	return ProviderOf(ctx).Tracer(scope).Start(ctx, name, trace.WithAttributes(attributes...))
}

func End(span trace.Span, err error) {
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}
