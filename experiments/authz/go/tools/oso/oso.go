package oso

import (
	"context"
	"errors"
	"slices"
	"strings"

	oso "github.com/osohq/go-oso-cloud/v2"

	"authz-experiments/app"
)

type Oso struct{ client oso.OsoClient }

// New uses the address and key of Oso's own dev server. The real thing is a hosted service.
func New() (app.Authz, error) {
	return Oso{oso.NewClient("http://127.0.0.1:55456", "e_0123456789_12345_osotesttoken01xiIn")}, nil
}

var types = map[string]string{
	"person": "Person", "team": "Team", "folder": "Folder", "doc": "Doc", "comment": "Comment", "company": "Company",
}

// sizes is how many values each kind of fact has, to clear them all.
var sizes = map[string]int{
	"has_role": 3, "has_relation": 3, "in_team": 2, "is_published": 1, "is_locked": 1,
	"shared": 3, "shared_until": 4, "role_allows": 3, "has_custom_role": 2,
}

func value(ref string) oso.Value {
	kind, id, _ := strings.Cut(ref, ":")
	return oso.NewValue(types[kind], id)
}

func factsOf(row app.Row) (facts []oso.Fact) {
	add := func(name string, args ...oso.Value) { facts = append(facts, oso.NewFact(name, args...)) }
	switch row := row.(type) {
	case app.Person:
		if row.Role != "guest" {
			add("has_role", value("person:"+row.ID), oso.String(row.Role), value("company:"+row.CompanyID))
		}
	case app.TeamMember:
		add("in_team", value("person:"+row.PersonID), value("team:"+row.TeamID))
	case app.Folder:
		folder := value("folder:" + row.ID)
		add("has_relation", folder, oso.String("company"), value("company:"+row.CompanyID))
		add("has_role", value("person:"+row.OwnerID), oso.String("owner"), folder)
		if row.ParentID != nil {
			add("has_relation", folder, oso.String("parent"), value("folder:"+*row.ParentID))
		}
	case app.Doc:
		doc := value("doc:" + row.ID)
		add("has_relation", doc, oso.String("company"), value("company:"+row.CompanyID))
		add("has_relation", doc, oso.String("folder"), value("folder:"+row.FolderID))
		add("has_role", value("person:"+row.AuthorID), oso.String("author"), doc)
		if row.Status == "published" {
			add("is_published", doc)
		}
		if row.Locked {
			add("is_locked", doc)
		}
	case app.Comment:
		comment := value("comment:" + row.ID)
		add("has_relation", comment, oso.String("doc"), value("doc:"+row.DocID))
		add("has_role", value("person:"+row.AuthorID), oso.String("author"), comment)
	case app.Share:
		if row.ExpiresAt == nil {
			add("shared", value(row.Who), oso.String(row.Role), value(row.Thing))
		} else {
			add("shared_until", value(row.Who), oso.String(row.Role), value(row.Thing), oso.Integer(row.ExpiresAt.Unix()))
		}
	case app.Role:
		for _, action := range row.Actions {
			add("role_allows", oso.NewValue("CustomRole", row.ID), oso.String(action), value("company:"+row.CompanyID))
		}
	case app.RoleMember:
		add("has_custom_role", value("person:"+row.PersonID), oso.NewValue("CustomRole", row.RoleID))
	}
	return facts
}

func (o Oso) batch(write func(tx oso.BatchTransaction) error) error {
	var failed error
	err := o.client.Batch(func(tx oso.BatchTransaction) { failed = write(tx) })
	return errors.Join(failed, err)
}

func (o Oso) Start(ctx context.Context) error {
	if err := o.client.Policy(app.Policy("oso/policy.polar")); err != nil {
		return err
	}
	rows, err := app.Everything(ctx)
	if err != nil {
		return err
	}
	return o.batch(func(tx oso.BatchTransaction) error {
		for name, size := range sizes {
			if err := tx.Delete(oso.NewFactPattern(name, make([]oso.ValuePattern, size)...)); err != nil {
				return err
			}
		}
		for _, row := range rows {
			for _, fact := range factsOf(row) {
				if err := tx.Insert(fact); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (o Oso) Changed(_ context.Context, before, after app.Row) error {
	return o.batch(func(tx oso.BatchTransaction) error {
		for _, fact := range factsOf(before) {
			if err := tx.Delete(fact); err != nil {
				return err
			}
		}
		for _, fact := range factsOf(after) {
			if err := tx.Insert(fact); err != nil {
				return err
			}
		}
		return nil
	})
}

// What an agent may do isn't in Oso. AgentCan is the app checking it.

func (o Oso) Can(_ context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	if !who.AgentCan(action) {
		return false, nil
	}
	return o.client.Authorize(value("person:"+who.ID), action, value(thing.String()))
}

func (o Oso) Allowed(_ context.Context, who app.Who, doc string) ([]string, error) {
	actions, err := o.client.Actions(value("person:"+who.ID), value("doc:"+doc))
	return slices.DeleteFunc(actions, func(action string) bool { return !who.AgentCan(action) }), err
}

func (o Oso) Docs(_ context.Context, who app.Who) ([]string, error) {
	if !who.AgentCan("view") {
		return nil, nil
	}
	return o.client.List(value("person:"+who.ID), "view", "Doc", nil)
}

func (o Oso) People(_ context.Context, doc string) ([]string, error) {
	person := oso.TypedVar("Person")
	allow := oso.NewQueryFact("allow", person, oso.String("view"), value("doc:"+doc))
	return o.client.BuildQuery(allow).EvaluateValues(person)
}
