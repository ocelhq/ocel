package app

import (
	"context"
	"slices"
)

var DocActions = []string{"view", "edit", "delete", "publish", "share", "lock"}

// Who is a person, or an agent acting for them that may only do what Only lists.
type Who struct {
	ID   string
	Only []string
}

func (w Who) AgentCan(action string) bool {
	return w.Only == nil || slices.Contains(w.Only, action)
}

// Thing is a doc, folder, comment or company.
type Thing struct{ Type, ID string }

func (t Thing) String() string { return t.Type + ":" + t.ID }

// Authz is everything the app asks of an authorization tool. One package in tools/ per tool.
type Authz interface {
	// Start runs when the app has started, or its data was reset.
	Start(ctx context.Context) error
	Can(ctx context.Context, who Who, action string, thing Thing) (bool, error)
	// Allowed is which buttons to show on a doc.
	Allowed(ctx context.Context, who Who, doc string) ([]string, error)
	// Docs is the docs someone can see.
	Docs(ctx context.Context, who Who) ([]string, error)
	// People is the people who can see a doc.
	People(ctx context.Context, doc string) ([]string, error)
	// Changed runs when the app changed a row. Only tools that keep their own copy need to know.
	Changed(ctx context.Context, before, after Row) error
}

// KeepsNothing is for tools that have no copy of the app's data.
type KeepsNothing struct{}

func (KeepsNothing) Start(context.Context) error             { return nil }
func (KeepsNothing) Changed(context.Context, Row, Row) error { return nil }

// Filter keeps the ids that pass, for tools that can only answer one question at a time.
func Filter(ids []string, can func(id string) (bool, error)) ([]string, error) {
	kept := []string{}
	for _, id := range ids {
		yes, err := can(id)
		if err != nil {
			return nil, err
		}
		if yes {
			kept = append(kept, id)
		}
	}
	return kept, nil
}
