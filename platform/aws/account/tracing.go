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
	var provider smithy.TracerProvider = coarse{smithyoteltracing.Adapt(tracing.ProviderOf(ctx))}
	return func(_ string, options any) {
		field := reflect.ValueOf(options).Elem().FieldByName("TracerProvider")
		if field.IsValid() {
			field.Set(reflect.ValueOf(provider))
		}
	}
}

type coarse struct{ smithy.TracerProvider }

func (c coarse) Tracer(scope string, options ...smithy.TracerOption) smithy.Tracer {
	return coarseTracer{c.TracerProvider.Tracer(scope, options...)}
}

type coarseTracer struct{ smithy.Tracer }

func (c coarseTracer) StartSpan(ctx context.Context, name string, options ...smithy.SpanOption) (context.Context, smithy.Span) {
	if slices.Contains(tooFineToTrace, name) {
		return smithy.NopTracerProvider{}.Tracer("").StartSpan(ctx, name)
	}
	return c.Tracer.StartSpan(ctx, name, options...)
}
