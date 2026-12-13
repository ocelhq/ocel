package progress

import (
	"context"
	"fmt"
	"time"

	"github.com/ocelhq/ocel/pkg/tracing"
)

type Kind int

const (
	Announced Kind = iota
	StepStarted
	StepUpdated
	StepEnded
	Changed
	Warned
	Noted
	Printed
)

type Step struct {
	Name    string
	Parent  *Step
	Started time.Time
}

type Event struct {
	Kind Kind
	At   time.Time
	Step *Step
	Text string
	Err  error
}

type Observer func(Event)

type (
	observerKey struct{}
	stepKey     struct{}
)

func WithObserver(ctx context.Context, observe Observer) context.Context {
	return context.WithValue(ctx, observerKey{}, observe)
}

func Start(ctx context.Context, format string, args ...any) (_ context.Context, end func(*error)) {
	step := &Step{Name: fmt.Sprintf(format, args...), Parent: current(ctx), Started: time.Now()}
	ctx, span := tracing.Start(context.WithValue(ctx, stepKey{}, step), step.Name)
	emit(ctx, StepStarted, step.Name, nil)
	return ctx, func(result *error) {
		if reason := recover(); reason != nil {
			err := fmt.Errorf("panic: %v", reason)
			emit(ctx, StepEnded, step.Name, err)
			tracing.End(span, err)
			panic(reason)
		}
		emit(ctx, StepEnded, step.Name, *result)
		tracing.End(span, *result)
	}
}

func Announce(ctx context.Context, format string, args ...any) {
	emit(ctx, Announced, fmt.Sprintf(format, args...), nil)
}

func Update(ctx context.Context, format string, args ...any) {
	emit(ctx, StepUpdated, fmt.Sprintf(format, args...), nil)
}

func Change(ctx context.Context, format string, args ...any) {
	emit(ctx, Changed, fmt.Sprintf(format, args...), nil)
}

func Warn(ctx context.Context, format string, args ...any) {
	emit(ctx, Warned, fmt.Sprintf(format, args...), nil)
}

func Note(ctx context.Context, format string, args ...any) {
	emit(ctx, Noted, fmt.Sprintf(format, args...), nil)
}

func emit(ctx context.Context, kind Kind, text string, err error) {
	if observe, ok := ctx.Value(observerKey{}).(Observer); ok {
		observe(Event{Kind: kind, At: time.Now(), Step: current(ctx), Text: text, Err: err})
	}
}

func current(ctx context.Context) *Step {
	step, _ := ctx.Value(stepKey{}).(*Step)
	return step
}

func (s *Step) Outermost() *Step {
	for s != nil && s.Parent != nil {
		s = s.Parent
	}
	return s
}
