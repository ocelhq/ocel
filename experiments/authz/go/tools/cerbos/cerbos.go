package cerbos

import (
	"context"
	"fmt"
	"strings"

	"github.com/cerbos/cerbos-sdk-go/cerbos"
	enginev1 "github.com/cerbos/cerbos/api/genpb/cerbos/engine/v1"

	"authz-experiments/app"
)

type Cerbos struct {
	app.KeepsNothing
	client *cerbos.GRPCClient
}

func New() (app.Authz, error) {
	client, err := cerbos.New("127.0.0.1:55454", cerbos.WithPlaintext())
	return Cerbos{client: client}, err
}

// principal is the person. Cerbos knows nothing about the app, so every question carries the
// person and the thing.
func principal(ctx context.Context, id string) (*cerbos.Principal, error) {
	me, err := app.GetFacts(ctx, id)
	if err != nil || me == nil {
		return nil, err
	}
	return cerbos.NewPrincipal(id, me.Role).WithAttributes(map[string]any{
		"companyId":    me.CompanyID,
		"actions":      me.Actions,
		"owns":         me.Owns,
		"editsFolders": me.EditsFolders,
		"viewsFolders": me.ViewsFolders,
		"editsDocs":    me.EditsDocs,
		"viewsDocs":    me.ViewsDocs,
	}), nil
}

func docAttributes(doc *app.Doc) map[string]any {
	return map[string]any{
		"id":        doc.ID,
		"companyId": doc.CompanyID,
		"folderId":  doc.FolderID,
		"authorId":  doc.AuthorID,
		"status":    doc.Status,
		"locked":    doc.Locked,
	}
}

func resource(ctx context.Context, thing app.Thing) (*cerbos.Resource, error) {
	found := cerbos.NewResource(thing.Type, thing.ID)
	switch thing.Type {
	case "folder":
		folder, err := app.GetFolder(ctx, thing.ID)
		if err != nil || folder == nil {
			return nil, err
		}
		return found.WithAttr("companyId", folder.CompanyID), nil
	case "doc":
		doc, err := app.GetDoc(ctx, thing.ID)
		if err != nil || doc == nil {
			return nil, err
		}
		return found.WithAttributes(docAttributes(doc)), nil
	case "comment":
		comment, doc, err := app.GetComment(ctx, thing.ID)
		if err != nil || doc == nil {
			return nil, err
		}
		return found.WithAttributes(docAttributes(doc)).WithAttr("writtenBy", comment.AuthorID), nil
	}
	return found, nil
}

// A rule can't see which action was asked for, so the app checks what an agent may do.

func (c Cerbos) Can(ctx context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	if !who.AgentCan(action) {
		return false, nil
	}
	me, err := principal(ctx, who.ID)
	if err != nil || me == nil {
		return false, err
	}
	what, err := resource(ctx, thing)
	if err != nil || what == nil {
		return false, err
	}
	return c.client.IsAllowed(ctx, me, what, action)
}

func (c Cerbos) Allowed(ctx context.Context, who app.Who, doc string) ([]string, error) {
	me, err := principal(ctx, who.ID)
	if err != nil || me == nil {
		return nil, err
	}
	what, err := resource(ctx, app.Thing{Type: "doc", ID: doc})
	if err != nil || what == nil {
		return nil, err
	}
	answer, err := c.client.CheckResources(ctx, me, cerbos.NewResourceBatch().Add(what, app.DocActions...))
	if err != nil {
		return nil, err
	}
	result := answer.GetResource(doc)
	return app.Filter(app.DocActions, func(action string) (bool, error) {
		return who.AgentCan(action) && result.IsAllowed(action), result.Err()
	})
}

// Docs asks Cerbos for the conditions that are left. It has no adapter for Go that makes them SQL,
// so this file has its own.
func (c Cerbos) Docs(ctx context.Context, who app.Who) ([]string, error) {
	me, err := principal(ctx, who.ID)
	if err != nil || me == nil || !who.AgentCan("view") {
		return nil, err
	}
	plan, err := c.client.PlanResources(ctx, me, cerbos.NewResource("doc", ""), "view")
	if err != nil {
		return nil, err
	}
	switch plan.Filter.Kind {
	case enginev1.PlanResourcesFilter_KIND_ALWAYS_DENIED:
		return nil, nil
	case enginev1.PlanResourcesFilter_KIND_ALWAYS_ALLOWED:
		return app.IDs(ctx, "select id from docs")
	}
	var sql writer
	where, err := sql.write(plan.Filter.Condition)
	if err != nil {
		return nil, err
	}
	return app.IDs(ctx, "select id from docs where "+where, sql.args...)
}

var columns = map[string]string{
	"request.resource.attr.id":        "id",
	"request.resource.attr.companyId": "company_id",
	"request.resource.attr.folderId":  "folder_id",
	"request.resource.attr.authorId":  "author_id",
	"request.resource.attr.status":    "status",
	"request.resource.attr.locked":    "locked",
}

type writer struct{ args []any }

func (w *writer) write(operand *enginev1.PlanResourcesFilter_Expression_Operand) (string, error) {
	switch node := operand.Node.(type) {
	case *enginev1.PlanResourcesFilter_Expression_Operand_Variable:
		column, ok := columns[node.Variable]
		if !ok {
			return "", fmt.Errorf("no column for %s", node.Variable)
		}
		return column, nil
	case *enginev1.PlanResourcesFilter_Expression_Operand_Value:
		value := node.Value.AsInterface()
		if list, ok := value.([]any); ok {
			texts := make([]string, len(list))
			for i, item := range list {
				texts[i] = fmt.Sprint(item)
			}
			value = texts
		}
		w.args = append(w.args, value)
		return fmt.Sprintf("$%d", len(w.args)), nil
	case *enginev1.PlanResourcesFilter_Expression_Operand_Expression:
		parts := make([]string, len(node.Expression.Operands))
		for i, operand := range node.Expression.Operands {
			part, err := w.write(operand)
			if err != nil {
				return "", err
			}
			parts[i] = part
		}
		switch operator := node.Expression.Operator; operator {
		case "and", "or":
			return "(" + strings.Join(parts, " "+operator+" ") + ")", nil
		case "not":
			return "not " + parts[0], nil
		case "eq":
			return "(" + parts[0] + " = " + parts[1] + ")", nil
		case "ne":
			return "(" + parts[0] + " <> " + parts[1] + ")", nil
		case "in":
			return "(" + parts[0] + " = any (" + parts[1] + "))", nil
		default:
			return "", fmt.Errorf("no SQL for %s", operator)
		}
	}
	return "", fmt.Errorf("no SQL for %T", operand.Node)
}

func (c Cerbos) People(ctx context.Context, doc string) ([]string, error) {
	people, err := app.Colleagues(ctx, doc)
	if err != nil {
		return nil, err
	}
	return app.Filter(people, func(id string) (bool, error) {
		return c.Can(ctx, app.Who{ID: id}, "view", app.Thing{Type: "doc", ID: doc})
	})
}
