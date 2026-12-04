package spicedb

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	v1 "github.com/authzed/authzed-go/proto/authzed/api/v1"
	"github.com/authzed/authzed-go/v1"
	"github.com/authzed/grpcutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/timestamppb"

	"authz-experiments/app"
)

type SpiceDB struct{ client *authzed.Client }

func New() (app.Authz, error) {
	client, err := authzed.NewClient("127.0.0.1:55451",
		grpcutil.WithInsecureBearerToken("local"),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	return SpiceDB{client}, err
}

// tuple is a relationship, as in doc:roadmap#viewer@team:design#member
type tuple struct {
	resource, relation, subject string
	until                       *time.Time
}

func (t tuple) same(other tuple) bool {
	return t.resource == other.resource && t.relation == other.relation && t.subject == other.subject
}

func tuplesOf(row app.Row) (tuples []tuple) {
	add := func(resource, relation, subject string) {
		tuples = append(tuples, tuple{resource, relation, subject, nil})
	}
	switch row := row.(type) {
	case app.Person:
		if row.Role != "guest" {
			add("company:"+row.CompanyID, row.Role, "person:"+row.ID)
		}
	case app.TeamMember:
		add("team:"+row.TeamID, "member", "person:"+row.PersonID)
	case app.Folder:
		add("folder:"+row.ID, "company", "company:"+row.CompanyID)
		add("folder:"+row.ID, "owner", "person:"+row.OwnerID)
		if row.ParentID != nil {
			add("folder:"+row.ID, "parent", "folder:"+*row.ParentID)
		}
	case app.Doc:
		add("doc:"+row.ID, "company", "company:"+row.CompanyID)
		add("doc:"+row.ID, "folder", "folder:"+row.FolderID)
		add("doc:"+row.ID, "author", "person:"+row.AuthorID)
		if row.Status == "published" {
			add("doc:"+row.ID, "published", "company:"+row.CompanyID)
		}
		if row.Locked {
			add("doc:"+row.ID, "locked", "person:*")
		}
	case app.Comment:
		add("comment:"+row.ID, "doc", "doc:"+row.DocID)
		add("comment:"+row.ID, "author", "person:"+row.AuthorID)
	case app.Share:
		who := row.Who
		if strings.HasPrefix(who, "team:") {
			who += "#member"
		}
		return []tuple{{row.Thing, row.Role, who, row.ExpiresAt}}
	case app.Role:
		for _, action := range row.Actions {
			add("company:"+row.CompanyID, "can_"+action, "role:"+row.ID+"#member")
		}
	case app.RoleMember:
		add("role:"+row.RoleID, "member", "person:"+row.PersonID)
	}
	return tuples
}

func object(ref string) *v1.ObjectReference {
	kind, id, _ := strings.Cut(ref, ":")
	return &v1.ObjectReference{ObjectType: kind, ObjectId: id}
}

func subject(ref string) *v1.SubjectReference {
	of, relation, _ := strings.Cut(ref, "#")
	return &v1.SubjectReference{Object: object(of), OptionalRelation: relation}
}

func update(operation v1.RelationshipUpdate_Operation, t tuple) *v1.RelationshipUpdate {
	relationship := &v1.Relationship{Resource: object(t.resource), Relation: t.relation, Subject: subject(t.subject)}
	if t.until != nil {
		relationship.OptionalExpiresAt = timestamppb.New(*t.until)
	}
	return &v1.RelationshipUpdate{Operation: operation, Relationship: relationship}
}

// now makes SpiceDB answer from its latest data. Without it an answer may be a few seconds old,
// so someone you just removed still gets in.
var now = &v1.Consistency{Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true}}

func (s SpiceDB) Start(ctx context.Context) error {
	if _, err := s.client.WriteSchema(ctx, &v1.WriteSchemaRequest{Schema: app.Policy("spicedb/schema.zed")}); err != nil {
		return err
	}
	for _, kind := range []string{"team", "role", "company", "folder", "doc", "comment"} {
		everything := &v1.RelationshipFilter{ResourceType: kind}
		if _, err := s.client.DeleteRelationships(ctx, &v1.DeleteRelationshipsRequest{RelationshipFilter: everything}); err != nil {
			return err
		}
	}
	rows, err := app.Everything(ctx)
	if err != nil {
		return err
	}
	var updates []*v1.RelationshipUpdate
	for _, row := range rows {
		for _, t := range tuplesOf(row) {
			updates = append(updates, update(v1.RelationshipUpdate_OPERATION_TOUCH, t))
		}
	}
	_, err = s.client.WriteRelationships(ctx, &v1.WriteRelationshipsRequest{Updates: updates})
	return err
}

func (s SpiceDB) Changed(ctx context.Context, before, after app.Row) error {
	var updates []*v1.RelationshipUpdate
	added := tuplesOf(after)
	for _, t := range tuplesOf(before) {
		if !slices.ContainsFunc(added, t.same) {
			updates = append(updates, update(v1.RelationshipUpdate_OPERATION_DELETE, t))
		}
	}
	for _, t := range added {
		updates = append(updates, update(v1.RelationshipUpdate_OPERATION_TOUCH, t))
	}
	_, err := s.client.WriteRelationships(ctx, &v1.WriteRelationshipsRequest{Updates: updates})
	return err
}

// What an agent may do isn't in SpiceDB. AgentCan is the app checking it.

func (s SpiceDB) Can(ctx context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	if !who.AgentCan(action) {
		return false, nil
	}
	answer, err := s.client.CheckPermission(ctx, &v1.CheckPermissionRequest{
		Resource:    object(thing.String()),
		Permission:  action,
		Subject:     subject("person:" + who.ID),
		Consistency: now,
	})
	return answer.GetPermissionship() == v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION, err
}

func (s SpiceDB) Allowed(ctx context.Context, who app.Who, doc string) ([]string, error) {
	asked := &v1.CheckBulkPermissionsRequest{Consistency: now}
	for _, action := range app.DocActions {
		asked.Items = append(asked.Items, &v1.CheckBulkPermissionsRequestItem{
			Resource: object("doc:" + doc), Permission: action, Subject: subject("person:" + who.ID),
		})
	}
	answer, err := s.client.CheckBulkPermissions(ctx, asked)
	if err != nil {
		return nil, err
	}
	var allowed []string
	for i, pair := range answer.Pairs {
		has := pair.GetItem().GetPermissionship() == v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION
		if action := app.DocActions[i]; has && who.AgentCan(action) {
			allowed = append(allowed, action)
		}
	}
	return allowed, nil
}

func (s SpiceDB) Docs(ctx context.Context, who app.Who) ([]string, error) {
	if !who.AgentCan("view") {
		return nil, nil
	}
	found, err := s.client.LookupResources(ctx, &v1.LookupResourcesRequest{
		ResourceObjectType: "doc",
		Permission:         "view",
		Subject:            subject("person:" + who.ID),
		Consistency:        now,
	})
	if err != nil {
		return nil, err
	}
	var docs []string
	for {
		doc, err := found.Recv()
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc.ResourceObjectId)
	}
}

func (s SpiceDB) People(ctx context.Context, doc string) ([]string, error) {
	found, err := s.client.LookupSubjects(ctx, &v1.LookupSubjectsRequest{
		Resource:          object("doc:" + doc),
		Permission:        "view",
		SubjectObjectType: "person",
		Consistency:       now,
	})
	if err != nil {
		return nil, err
	}
	var people []string
	for {
		person, err := found.Recv()
		if errors.Is(err, io.EOF) {
			return people, nil
		}
		if err != nil {
			return nil, err
		}
		people = append(people, person.Subject.SubjectObjectId)
	}
}
