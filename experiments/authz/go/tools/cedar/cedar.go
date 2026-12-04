package cedar

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/ast"

	"authz-experiments/app"
)

type Cedar struct{ app.KeepsNothing }

func New() (app.Authz, error) { return Cedar{}, nil }

var types = map[string]cedar.EntityType{
	"person": "Person", "team": "Team", "role": "Role", "folder": "Folder", "doc": "Doc", "comment": "Comment", "company": "Company",
}

func uid(ref string) cedar.EntityUID {
	kind, id, _ := strings.Cut(ref, ":")
	return cedar.NewEntityUID(types[kind], cedar.String(id))
}

func action(name string) cedar.EntityUID { return cedar.NewEntityUID("Action", cedar.String(name)) }

func actions(names ...string) (uids []cedar.EntityUID) {
	for _, name := range names {
		uids = append(uids, action(name))
	}
	return uids
}

// grants are the policies in templates.cedar, built by hand because the Go version of Cedar has no
// templates. There is one for every folder owner, every share and every role a customer makes.
func grants(me *app.Person, held app.Held) (policies []*ast.Policy) {
	person, company := uid("person:"+me.ID), uid("company:"+me.CompanyID)
	comments := func(who, where cedar.EntityUID) *ast.Policy {
		return ast.Permit().PrincipalIn(who).ActionEq(action("delete")).ResourceIsIn("Comment", where)
	}
	for _, id := range held.Owns {
		folder := uid("folder:" + id)
		policies = append(policies,
			ast.Permit().PrincipalEq(person).ActionInSet(actions("view", "edit", "share", "add")...).ResourceIn(folder),
			comments(person, folder),
		)
	}
	for _, share := range held.Shares {
		who, thing := uid(share.Who), uid(share.Thing)
		if share.Role == "viewer" {
			policies = append(policies, ast.Permit().PrincipalIn(who).ActionEq(action("view")).ResourceIn(thing))
			continue
		}
		policies = append(policies,
			ast.Permit().PrincipalIn(who).ActionInSet(actions("view", "edit", "add")...).ResourceIn(thing),
			comments(who, thing),
		)
	}
	for _, role := range held.Roles {
		for _, name := range role.Actions {
			policies = append(policies, ast.Permit().PrincipalIn(uid("role:"+role.ID)).ActionEq(action(name)).ResourceIsIn("Doc", company))
			if name == "edit" {
				policies = append(policies, comments(uid("role:"+role.ID), company))
			}
		}
	}
	return policies
}

// asking is everything loaded for one person. Cedar stores nothing, so the app loads what the
// question might need.
type asking struct {
	who      app.Who
	policies *cedar.PolicySet
	entities cedar.EntityMap
}

func (a asking) add(ref string, parents []cedar.EntityUID, attributes cedar.RecordMap) {
	id := uid(ref)
	a.entities[id] = cedar.Entity{UID: id, Parents: cedar.NewEntityUIDSet(parents...), Attributes: cedar.NewRecord(attributes)}
}

func (a asking) addDoc(doc app.Doc) {
	a.add("doc:"+doc.ID, []cedar.EntityUID{uid("folder:" + doc.FolderID)}, cedar.RecordMap{
		"company":   uid("company:" + doc.CompanyID),
		"author":    uid("person:" + doc.AuthorID),
		"published": cedar.Boolean(doc.Status == "published"),
		"locked":    cedar.Boolean(doc.Locked),
	})
}

func (a asking) addComment(comment app.Comment) {
	doc := uid("doc:" + comment.DocID)
	a.add("comment:"+comment.ID, []cedar.EntityUID{doc}, cedar.RecordMap{
		"doc": doc, "author": uid("person:" + comment.AuthorID),
	})
}

func load(ctx context.Context, who app.Who) (*asking, error) {
	me, err := app.GetPerson(ctx, who.ID)
	if err != nil || me == nil {
		return nil, err
	}
	held, err := app.GetHeld(ctx, who.ID)
	if err != nil {
		return nil, err
	}
	policies, err := cedar.NewPolicySetFromBytes("policies.cedar", []byte(app.Policy("cedar/policies.cedar")))
	if err != nil {
		return nil, err
	}
	for i, policy := range grants(me, held) {
		policies.Add(cedar.PolicyID(fmt.Sprintf("grant%d", i)), cedar.NewPolicyFromAST(policy))
	}

	asking := &asking{who, policies, cedar.EntityMap{}}
	company := uid("company:" + me.CompanyID)
	var groups []cedar.EntityUID
	for _, team := range held.Teams {
		groups = append(groups, uid("team:"+team))
	}
	for _, role := range held.Roles {
		groups = append(groups, uid("role:"+role.ID))
	}
	asking.add("person:"+me.ID, groups, cedar.RecordMap{"company": company, "role": cedar.String(me.Role)})
	folders, err := app.All[app.Folder](ctx, "select * from folders where company_id = $1", me.CompanyID)
	for _, folder := range folders {
		parent := company
		if folder.ParentID != nil {
			parent = uid("folder:" + *folder.ParentID)
		}
		asking.add("folder:"+folder.ID, []cedar.EntityUID{parent}, nil)
	}
	return asking, err
}

func (a asking) ask(name string, thing app.Thing) (bool, error) {
	context := cedar.RecordMap{"action": cedar.String(name)}
	if a.who.Only != nil {
		var only []cedar.Value
		for _, name := range a.who.Only {
			only = append(only, cedar.String(name))
		}
		context["only"] = cedar.NewSet(only...)
	}
	decision, diagnostic := cedar.Authorize(a.policies, a.entities, cedar.Request{
		Principal: uid("person:" + a.who.ID),
		Action:    action(name),
		Resource:  uid(thing.String()),
		Context:   cedar.NewRecord(context),
	})
	// A policy that fails is skipped, and a skipped forbid lets people in.
	var failed []error
	for _, problem := range diagnostic.Errors {
		failed = append(failed, errors.New(problem.String()))
	}
	return decision == cedar.Allow, errors.Join(failed...)
}

func (c Cedar) Can(ctx context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	me, err := load(ctx, who)
	if err != nil || me == nil {
		return false, err
	}
	switch thing.Type {
	case "doc":
		doc, err := app.GetDoc(ctx, thing.ID)
		if err != nil || doc == nil {
			return false, err
		}
		me.addDoc(*doc)
	case "comment":
		comment, doc, err := app.GetComment(ctx, thing.ID)
		if err != nil || doc == nil {
			return false, err
		}
		me.addDoc(*doc)
		me.addComment(*comment)
	}
	return me.ask(action, thing)
}

func (c Cedar) Allowed(ctx context.Context, who app.Who, id string) ([]string, error) {
	me, err := load(ctx, who)
	if err != nil || me == nil {
		return nil, err
	}
	doc, err := app.GetDoc(ctx, id)
	if err != nil || doc == nil {
		return nil, err
	}
	me.addDoc(*doc)
	return app.Filter(app.DocActions, func(action string) (bool, error) {
		return me.ask(action, app.Thing{Type: "doc", ID: id})
	})
}

// Docs loads and checks every doc in the company, because there is no "what can they see?".
func (c Cedar) Docs(ctx context.Context, who app.Who) ([]string, error) {
	me, err := load(ctx, who)
	if err != nil || me == nil {
		return nil, err
	}
	docs, err := app.CompanyDocs(ctx, who.ID)
	if err != nil {
		return nil, err
	}
	for _, doc := range docs {
		me.addDoc(doc)
	}
	return app.Filter(app.DocIDs(docs), func(id string) (bool, error) {
		return me.ask("view", app.Thing{Type: "doc", ID: id})
	})
}

func (c Cedar) People(ctx context.Context, doc string) ([]string, error) {
	people, err := app.Colleagues(ctx, doc)
	if err != nil {
		return nil, err
	}
	return app.Filter(people, func(id string) (bool, error) {
		return c.Can(ctx, app.Who{ID: id}, "view", app.Thing{Type: "doc", ID: doc})
	})
}
