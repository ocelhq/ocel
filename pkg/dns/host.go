package dns

import (
	"context"
	"fmt"

	"github.com/ocelhq/ocel/pkg/resource"
)

type Record struct {
	Name  string
	Type  string
	Value string
}

type Host interface {
	Name() string
	Check(ctx context.Context) error
	Set(ctx context.Context, owner string, records []Record) error
	Delete(ctx context.Context, owner string, records []Record) error
	ListResources(ctx context.Context, owner string, records []Record) ([]resource.Resource, error)
}

type TakenError struct {
	Name   string
	Holder string
}

func (e *TakenError) Error() string {
	return fmt.Sprintf("%s already has %s", e.Name, e.Holder)
}
