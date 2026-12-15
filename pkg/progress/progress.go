package progress

import (
	"context"
	"fmt"
	"time"

	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/pkg/tracing"
)

type Kind int

const (
	Announced Kind = iota
	StepStarted
	StepUpdated
	StepEnded
	Created
	Deleted
	Warned
	Noted
	Printed
	Asked
)

type Step struct {
	Name    string
	Format  string
	Parent  *Step
	Started time.Time
}

func (s *Step) IsIn(ancestor *Step) bool {
	for ; s != nil; s = s.Parent {
		if s == ancestor {
			return true
		}
	}
	return false
}

type Event struct {
	Kind Kind
	At   time.Time
	Step *Step
	Text string
	Err  error

	Resource resource.Resource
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
	step := &Step{Name: fmt.Sprintf(format, args...), Format: format, Parent: current(ctx), Started: time.Now()}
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

func ReportCreated(ctx context.Context, typ, id string) {
	send(ctx, Event{Kind: Created, Resource: resource.New(typ, id)})
}

func ReportDeleted(ctx context.Context, typ, id string) {
	send(ctx, Event{Kind: Deleted, Resource: resource.New(typ, id)})
}

func Warn(ctx context.Context, format string, args ...any) {
	emit(ctx, Warned, fmt.Sprintf(format, args...), nil)
}

func Ask(ctx context.Context, format string, args ...any) {
	emit(ctx, Asked, fmt.Sprintf(format, args...), nil)
}

func Note(ctx context.Context, format string, args ...any) {
	emit(ctx, Noted, fmt.Sprintf(format, args...), nil)
}

func emit(ctx context.Context, kind Kind, text string, err error) {
	send(ctx, Event{Kind: kind, Text: text, Err: err})
}

func send(ctx context.Context, e Event) {
	if observe, ok := ctx.Value(observerKey{}).(Observer); ok {
		e.At, e.Step = time.Now(), current(ctx)
		observe(e)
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
