package openfga

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	openfga "github.com/openfga/go-sdk"
	"github.com/openfga/go-sdk/client"
	"github.com/openfga/language/pkg/go/transformer"

	"authz-experiments/app"
)

const url = "http://127.0.0.1:55452"

type OpenFGA struct{ client *client.OpenFgaClient }

func New() (app.Authz, error) { return &OpenFGA{}, nil }

type tuple = client.ClientTupleKey

func tuplesOf(row app.Row) (tuples []tuple) {
	add := func(user, relation, object string) {
		tuples = append(tuples, tuple{User: user, Relation: relation, Object: object})
	}
	switch row := row.(type) {
	case app.Person:
		if row.Role != "guest" {
			add("person:"+row.ID, row.Role, "company:"+row.CompanyID)
		}
	case app.TeamMember:
		add("person:"+row.PersonID, "member", "team:"+row.TeamID)
	case app.Folder:
		add("company:"+row.CompanyID, "company", "folder:"+row.ID)
		add("person:"+row.OwnerID, "owner", "folder:"+row.ID)
		if row.ParentID != nil {
			add("folder:"+*row.ParentID, "parent", "folder:"+row.ID)
		}
	case app.Doc:
		add("company:"+row.CompanyID, "company", "doc:"+row.ID)
		add("folder:"+row.FolderID, "folder", "doc:"+row.ID)
		add("person:"+row.AuthorID, "author", "doc:"+row.ID)
		if row.Status == "published" {
			add("company:"+row.CompanyID, "published", "doc:"+row.ID)
		}
		if row.Locked {
			add("person:*", "locked", "doc:"+row.ID)
		}
	case app.Comment:
		add("doc:"+row.DocID, "doc", "comment:"+row.ID)
		add("person:"+row.AuthorID, "author", "comment:"+row.ID)
	case app.Share:
		who := row.Who
		if strings.HasPrefix(who, "team:") {
			who += "#member"
		}
		add(who, row.Role, row.Thing)
		if row.ExpiresAt != nil {
			context := map[string]any{"until": row.ExpiresAt.Format(time.RFC3339Nano)}
			tuples[0].Condition = &openfga.RelationshipCondition{Name: "not_ended", Context: &context}
		}
	case app.Role:
		for _, action := range row.Actions {
			add("role:"+row.ID+"#member", "can_"+action, "company:"+row.CompanyID)
		}
	case app.RoleMember:
		add("person:"+row.PersonID, "member", "role:"+row.RoleID)
	}
	return tuples
}

func (o *OpenFGA) Start(ctx context.Context) error {
	setup, err := client.NewSdkClient(&client.ClientConfiguration{ApiUrl: url})
	if err != nil {
		return err
	}
	made, err := setup.CreateStore(ctx).Body(client.ClientCreateStoreRequest{Name: "docs"}).Execute()
	if err != nil {
		return err
	}
	o.client, err = client.NewSdkClient(&client.ClientConfiguration{ApiUrl: url, StoreId: made.Id})
	if err != nil {
		return err
	}
	text, err := transformer.TransformDSLToJSON(app.Policy("openfga/model.fga"))
	if err != nil {
		return err
	}
	var model client.ClientWriteAuthorizationModelRequest
	if err := json.Unmarshal([]byte(text), &model); err != nil {
		return err
	}
	if _, err := o.client.WriteAuthorizationModel(ctx).Body(model).Execute(); err != nil {
		return err
	}
	rows, err := app.Everything(ctx)
	if err != nil {
		return err
	}
	var tuples []tuple
	for _, row := range rows {
		tuples = append(tuples, tuplesOf(row)...)
	}
	_, err = o.client.WriteTuples(ctx).Body(tuples).Execute()
	return err
}

func (o *OpenFGA) Changed(ctx context.Context, before, after app.Row) error {
	old, now := tuplesOf(before), tuplesOf(after)
	without := func(all, remove []tuple) []tuple {
		return slices.DeleteFunc(slices.Clone(all), func(t tuple) bool {
			return slices.ContainsFunc(remove, func(other tuple) bool { return reflect.DeepEqual(t, other) })
		})
	}
	// One request can't delete a tuple and write it again with a new end date, so this is two.
	var deletes []client.ClientTupleKeyWithoutCondition
	for _, t := range without(old, now) {
		deletes = append(deletes, client.ClientTupleKeyWithoutCondition{User: t.User, Relation: t.Relation, Object: t.Object})
	}
	if len(deletes) > 0 {
		if _, err := o.client.Write(ctx).Body(client.ClientWriteRequest{Deletes: deletes}).Execute(); err != nil {
			return err
		}
	}
	if writes := without(now, old); len(writes) > 0 {
		_, err := o.client.Write(ctx).Body(client.ClientWriteRequest{Writes: writes}).Execute()
		return err
	}
	return nil
}

// now goes with every question, for shares that end.
func now() *map[string]any {
	return &map[string]any{"now": time.Now().UTC().Format(time.RFC3339Nano)}
}

// fresh makes OpenFGA skip its cache.
var fresh = openfga.CONSISTENCYPREFERENCE_HIGHER_CONSISTENCY.Ptr()

// What an agent may do isn't in OpenFGA. AgentCan is the app checking it.

func (o *OpenFGA) Can(ctx context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	if !who.AgentCan(action) {
		return false, nil
	}
	answer, err := o.client.Check(ctx).
		Body(client.ClientCheckRequest{User: "person:" + who.ID, Relation: action, Object: thing.String(), Context: now()}).
		Options(client.ClientCheckOptions{Consistency: fresh}).
		Execute()
	if err != nil {
		return false, err
	}
	return answer.GetAllowed(), nil
}

func (o *OpenFGA) Allowed(ctx context.Context, who app.Who, doc string) ([]string, error) {
	answer, err := o.client.ListRelations(ctx).
		Body(client.ClientListRelationsRequest{
			User: "person:" + who.ID, Object: "doc:" + doc, Relations: app.DocActions, Context: now(),
		}).
		Options(client.ClientListRelationsOptions{Consistency: fresh}).
		Execute()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(answer.Relations, func(action string) bool { return !who.AgentCan(action) }), nil
}

func (o *OpenFGA) Docs(ctx context.Context, who app.Who) ([]string, error) {
	if !who.AgentCan("view") {
		return nil, nil
	}
	answer, err := o.client.ListObjects(ctx).
		Body(client.ClientListObjectsRequest{User: "person:" + who.ID, Relation: "view", Type: "doc", Context: now()}).
		Options(client.ClientListObjectsOptions{Consistency: fresh}).
		Execute()
	if err != nil {
		return nil, err
	}
	var docs []string
	for _, object := range answer.Objects {
		docs = append(docs, strings.TrimPrefix(object, "doc:"))
	}
	return docs, nil
}

func (o *OpenFGA) People(ctx context.Context, doc string) ([]string, error) {
	answer, err := o.client.ListUsers(ctx).
		Body(client.ClientListUsersRequest{
			Object:      openfga.FgaObject{Type: "doc", Id: doc},
			Relation:    "view",
			UserFilters: []openfga.UserTypeFilter{{Type: "person"}},
			Context:     now(),
		}).
		Options(client.ClientListUsersOptions{Consistency: fresh}).
		Execute()
	if err != nil {
		return nil, err
	}
	var people []string
	for _, user := range answer.Users {
		people = append(people, user.Object.Id)
	}
	return people, nil
}
