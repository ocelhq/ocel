package casbin

import (
	"context"
	"slices"
	"time"

	"github.com/casbin/casbin/v3"

	"authz-experiments/app"
)

type Casbin struct{ enforcer *casbin.SyncedEnforcer }

func New() (app.Authz, error) { return &Casbin{}, nil }

type rule struct {
	kind string // p, g or g2
	args []string
}

func (r rule) same(other rule) bool { return r.kind == other.kind && slices.Equal(r.args, other.args) }

func allow(who, thing, why string, until string, actions ...string) (rules []rule) {
	for _, action := range actions {
		rules = append(rules, rule{"p", []string{who, thing, action, why, until, "allow"}})
	}
	return rules
}

func deny(who, thing, why string, actions ...string) (rules []rule) {
	for _, action := range actions {
		rules = append(rules, rule{"p", []string{who, thing, action, why, "", "deny"}})
	}
	return rules
}

// rulesOf turns every row of the app into rules, and they all live in this process's memory.
func rulesOf(row app.Row) (rules []rule) {
	in := func(kind, what, of string) { rules = append(rules, rule{kind, []string{what, of}}) }
	switch row := row.(type) {
	case app.Person:
		in("g", "person:"+row.ID, row.Role+":"+row.CompanyID)
		in("g", "person:"+row.ID, "everyone:"+row.CompanyID)
		everything := append([]string{"add", "manage"}, app.DocActions...)
		return append(rules, allow("admin:"+row.CompanyID, "company:"+row.CompanyID, "admin", "", everything...)...)
	case app.TeamMember:
		in("g", "person:"+row.PersonID, "team:"+row.TeamID)
	case app.Folder:
		parent := "company:" + row.CompanyID
		if row.ParentID != nil {
			parent = "folder:" + *row.ParentID
		}
		in("g2", "folder:"+row.ID, parent)
		return append(rules, allow("person:"+row.OwnerID, "folder:"+row.ID, "owner", "", "view", "edit", "share", "add")...)
	case app.Doc:
		doc, author := "doc:"+row.ID, "person:"+row.AuthorID
		in("g2", doc, "folder:"+row.FolderID)
		rules = append(rules, allow(author, doc, "author", "", "view", "edit", "delete", "share")...)
		rules = append(rules, deny(author, doc, "author", "publish")...)
		if row.Status == "published" {
			rules = append(rules, allow("member:"+row.CompanyID, doc, "published", "", "view")...)
		}
		if row.Locked {
			rules = append(rules, deny("everyone:"+row.CompanyID, doc, "locked", "edit", "delete")...)
		}
	case app.Comment:
		in("g2", "comment:"+row.ID, "doc:"+row.DocID)
		return append(rules, allow("person:"+row.AuthorID, "comment:"+row.ID, "author", "", "edit")...)
	case app.Share:
		until := ""
		if row.ExpiresAt != nil {
			until = row.ExpiresAt.Format(time.RFC3339Nano)
		}
		if row.Role == "editor" {
			return allow(row.Who, row.Thing, "share", until, "view", "edit", "add")
		}
		return allow(row.Who, row.Thing, "share", until, "view")
	case app.Role:
		return allow("role:"+row.ID, "company:"+row.CompanyID, "role", "", row.Actions...)
	case app.RoleMember:
		in("g", "person:"+row.PersonID, "role:"+row.RoleID)
	}
	return rules
}

func notEnded(args ...any) (any, error) {
	until, _ := args[0].(string)
	if until == "" {
		return true, nil
	}
	end, err := time.Parse(time.RFC3339Nano, until)
	return end.After(time.Now()), err
}

func (c *Casbin) Start(ctx context.Context) error {
	enforcer, err := casbin.NewSyncedEnforcer("../policies/casbin/model.conf")
	if err != nil {
		return err
	}
	enforcer.AddFunction("notEnded", notEnded)
	c.enforcer = enforcer
	rows, err := app.Everything(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := c.Changed(ctx, nil, row); err != nil {
			return err
		}
	}
	return nil
}

func (c *Casbin) Changed(_ context.Context, before, after app.Row) error {
	old, now := rulesOf(before), rulesOf(after)
	for _, rule := range old {
		if slices.ContainsFunc(now, rule.same) {
			continue
		}
		var err error
		if rule.kind == "p" {
			_, err = c.enforcer.RemovePolicy(rule.args)
		} else {
			_, err = c.enforcer.RemoveNamedGroupingPolicy(rule.kind, rule.args)
		}
		if err != nil {
			return err
		}
	}
	for _, rule := range now {
		if slices.ContainsFunc(old, rule.same) {
			continue
		}
		var err error
		if rule.kind == "p" {
			_, err = c.enforcer.AddPolicy(rule.args)
		} else {
			_, err = c.enforcer.AddNamedGroupingPolicy(rule.kind, rule.args)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Casbin) Can(_ context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	if !who.AgentCan(action) {
		return false, nil
	}
	// Deleting a comment takes its author, or anyone who can edit the doc it's in.
	if thing.Type == "comment" {
		action = "edit"
	}
	return c.enforcer.Enforce("person:"+who.ID, thing.String(), action)
}

func (c *Casbin) Allowed(ctx context.Context, who app.Who, doc string) ([]string, error) {
	return app.Filter(app.DocActions, func(action string) (bool, error) {
		return c.Can(ctx, who, action, app.Thing{Type: "doc", ID: doc})
	})
}

// Docs checks every doc in the company, because there is no "what can they see?".
func (c *Casbin) Docs(ctx context.Context, who app.Who) ([]string, error) {
	docs, err := app.CompanyDocs(ctx, who.ID)
	if err != nil {
		return nil, err
	}
	return app.Filter(app.DocIDs(docs), func(id string) (bool, error) {
		return c.Can(ctx, who, "view", app.Thing{Type: "doc", ID: id})
	})
}

func (c *Casbin) People(ctx context.Context, doc string) ([]string, error) {
	people, err := app.Colleagues(ctx, doc)
	if err != nil {
		return nil, err
	}
	return app.Filter(people, func(id string) (bool, error) {
		return c.Can(ctx, app.Who{ID: id}, "view", app.Thing{Type: "doc", ID: doc})
	})
}
