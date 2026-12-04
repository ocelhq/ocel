package opa

import (
	"context"
	"slices"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"
	"github.com/open-policy-agent/opa/v1/rego/compile"

	"authz-experiments/app"
)

// OPA is a Go library, so here it runs inside the app and needs no server.
type OPA struct {
	app.KeepsNothing
	questions map[string]rego.PreparedEvalQuery
	list      *compile.Prepared
}

func New() (app.Authz, error) {
	ctx := context.Background()
	policy := rego.Module("app.rego", app.Policy("opa/app.rego"))
	opa := OPA{questions: map[string]rego.PreparedEvalQuery{}}
	for _, kind := range []string{"doc", "folder", "comment", "company"} {
		question, err := rego.New(policy, rego.Query("data.app."+kind)).PrepareForEval(ctx)
		if err != nil {
			return nil, err
		}
		opa.questions[kind] = question
	}
	var err error
	opa.list, err = compile.New(
		compile.Rego(policy),
		compile.ParsedQuery(ast.MustParseBody("data.app.list")),
		compile.ParsedUnknowns(ast.MustParseTerm("input.docs")),
		compile.Target("sql", "postgresql"),
		// OPA writes SQL with the names from the policy, so it needs to know the columns behind them.
		compile.Mappings(map[string]any{"docs": map[string]any{
			"companyId": "company_id", "folderId": "folder_id", "authorId": "author_id",
		}}),
	).Prepare(ctx)
	return opa, err
}

// person is who asks. OPA knows nothing about the app, so every question carries the person and
// the thing.
func person(ctx context.Context, who app.Who) (map[string]any, error) {
	me, err := app.GetFacts(ctx, who.ID)
	if err != nil || me == nil {
		return nil, err
	}
	input := map[string]any{"user": me}
	if who.Only != nil {
		input["only"] = who.Only
	}
	return input, nil
}

func (o OPA) ask(ctx context.Context, who app.Who, thing app.Thing) ([]string, error) {
	input, err := person(ctx, who)
	if err != nil || input == nil {
		return nil, err
	}
	switch thing.Type {
	case "company":
		input["company"] = map[string]any{"id": thing.ID}
	case "folder":
		input["folder"], err = app.GetFolder(ctx, thing.ID)
	case "doc":
		input["docs"], err = app.GetDoc(ctx, thing.ID)
	case "comment":
		input["comment"], input["docs"], err = app.GetComment(ctx, thing.ID)
	}
	if err != nil {
		return nil, err
	}
	answer, err := o.questions[thing.Type].Eval(ctx, rego.EvalInput(input))
	if err != nil || len(answer) == 0 {
		return nil, err
	}
	var allowed []string
	for _, action := range answer[0].Expressions[0].Value.([]any) {
		allowed = append(allowed, action.(string))
	}
	return allowed, nil
}

func (o OPA) Can(ctx context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	allowed, err := o.ask(ctx, who, thing)
	return slices.Contains(allowed, action), err
}

func (o OPA) Allowed(ctx context.Context, who app.Who, doc string) ([]string, error) {
	return o.ask(ctx, who, app.Thing{Type: "doc", ID: doc})
}

// Docs has OPA turn the rule into a where clause, and the app runs it.
func (o OPA) Docs(ctx context.Context, who app.Who) ([]string, error) {
	input, err := person(ctx, who)
	if err != nil || input == nil {
		return nil, err
	}
	filters, err := o.list.Compile(ctx, rego.EvalInput(input))
	if err != nil {
		return nil, err
	}
	// No query means nothing is allowed, an empty one means everything is.
	where, ok := filters.One().Query.(string)
	if !ok {
		return nil, nil
	}
	return app.IDs(ctx, "select id from docs "+where)
}

func (o OPA) People(ctx context.Context, doc string) ([]string, error) {
	people, err := app.Colleagues(ctx, doc)
	if err != nil {
		return nil, err
	}
	return app.Filter(people, func(id string) (bool, error) {
		return o.Can(ctx, app.Who{ID: id}, "view", app.Thing{Type: "doc", ID: doc})
	})
}
