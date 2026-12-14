package account

import (
	"context"
	"reflect"
	"slices"

	smithy "github.com/aws/smithy-go/tracing"
	"github.com/aws/smithy-go/tracing/smithyoteltracing"

	"github.com/ocelhq/ocel/pkg/tracing"
)

var tooFineToTrace = []string{
	"OperationSerializer", "RetryLoop", "ResolveAuthScheme", "GetIdentity",
	"ResolveEndpoint", "ComputePayloadSHA256", "SignRequest", "OperationDeserializer",
}

func traceCalls(ctx context.Context) func(service string, options any) {
	var provider smithy.TracerProvider = filteringProvider{smithyoteltracing.Adapt(tracing.ProviderOf(ctx))}
	return func(_ string, options any) {
		field := reflect.ValueOf(options).Elem().FieldByName("TracerProvider")
		if field.IsValid() {
			field.Set(reflect.ValueOf(provider))
		}
	}
}

type filteringProvider struct{ smithy.TracerProvider }

func (c filteringProvider) Tracer(scope string, options ...smithy.TracerOption) smithy.Tracer {
	return filteringTracer{c.TracerProvider.Tracer(scope, options...)}
}

type filteringTracer struct{ smithy.Tracer }

func (c filteringTracer) StartSpan(ctx context.Context, name string, options ...smithy.SpanOption) (context.Context, smithy.Span) {
	if slices.Contains(tooFineToTrace, name) {
		return smithy.NopTracerProvider{}.Tracer("").StartSpan(ctx, name)
	}
	return c.Tracer.StartSpan(ctx, name, options...)
}
