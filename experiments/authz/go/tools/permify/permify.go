package permify

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	v1 "buf.build/gen/go/permifyco/permify/protocolbuffers/go/base/v1"
	permify "github.com/Permify/permify-go/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	"authz-experiments/app"
)

type Permify struct {
	client *permify.Client
	tenant string
	// snapToken is from the last write. Sending it back is what makes a check see that write.
	snapToken string
}

func New() (app.Authz, error) {
	client, err := permify.NewClient(
		permify.Config{Endpoint: "127.0.0.1:55453"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	return &Permify{client: client}, err
}

// tuple is a relationship, as in doc:roadmap viewer team:design#member
type tuple struct{ entity, relation, subject string }

type attribute struct {
	entity, name string
	value        proto.Message
}

func dataOf(row app.Row) (tuples []tuple, attributes []attribute) {
	add := func(entity, relation, subject string) {
		tuples = append(tuples, tuple{entity, relation, subject})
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
		attributes = append(attributes, attribute{"doc:" + row.ID, "locked", &v1.BooleanValue{Data: row.Locked}})
	case app.Comment:
		add("comment:"+row.ID, "doc", "doc:"+row.DocID)
		add("comment:"+row.ID, "author", "person:"+row.AuthorID)
	case app.Share:
		who := row.Who
		if strings.HasPrefix(who, "team:") {
			who += "#member"
		}
		if row.ExpiresAt == nil {
			add(row.Thing, row.Role, who)
			break
		}
		share := "share:" + strings.ReplaceAll(row.Thing+"-"+row.Who, ":", "_")
		add(row.Thing, row.Role+"_until", share)
		add(share, "with", who)
		until := &v1.DoubleValue{Data: float64(row.ExpiresAt.UnixMilli())}
		attributes = append(attributes, attribute{share, "until", until})
	case app.Role:
		for _, action := range row.Actions {
			add("company:"+row.CompanyID, "can_"+action, "role:"+row.ID+"#member")
		}
	case app.RoleMember:
		add("role:"+row.RoleID, "member", "person:"+row.PersonID)
	}
	return tuples, attributes
}

func entity(ref string) *v1.Entity {
	kind, id, _ := strings.Cut(ref, ":")
	return &v1.Entity{Type: kind, Id: id}
}

func subject(ref string) *v1.Subject {
	of, relation, _ := strings.Cut(ref, "#")
	return &v1.Subject{Type: entity(of).Type, Id: entity(of).Id, Relation: relation}
}

func (p *Permify) Start(ctx context.Context) error {
	p.tenant = fmt.Sprintf("docs-%d", time.Now().UnixNano())
	if _, err := p.client.Tenancy.Create(ctx, &v1.TenantCreateRequest{Id: p.tenant, Name: "docs"}); err != nil {
		return err
	}
	schema := &v1.SchemaWriteRequest{TenantId: p.tenant, Schema: app.Policy("permify/schema.perm")}
	if _, err := p.client.Schema.Write(ctx, schema); err != nil {
		return err
	}
	rows, err := app.Everything(ctx)
	if err != nil {
		return err
	}
	var tuples []tuple
	var attributes []attribute
	for _, row := range rows {
		t, a := dataOf(row)
		tuples, attributes = append(tuples, t...), append(attributes, a...)
	}
	return p.write(ctx, tuples, attributes)
}

func (p *Permify) write(ctx context.Context, tuples []tuple, attributes []attribute) error {
	body := &v1.DataWriteRequest{TenantId: p.tenant, Metadata: &v1.DataWriteRequestMetadata{}}
	for _, t := range tuples {
		body.Tuples = append(body.Tuples, &v1.Tuple{Entity: entity(t.entity), Relation: t.relation, Subject: subject(t.subject)})
	}
	for _, a := range attributes {
		value, err := anypb.New(a.value)
		if err != nil {
			return err
		}
		body.Attributes = append(body.Attributes, &v1.Attribute{Entity: entity(a.entity), Attribute: a.name, Value: value})
	}
	written, err := p.client.Data.Write(ctx, body)
	if err != nil {
		return err
	}
	p.snapToken = written.SnapToken
	return nil
}

func (p *Permify) Changed(ctx context.Context, before, after app.Row) error {
	old, _ := dataOf(before)
	tuples, attributes := dataOf(after)
	for _, t := range old {
		if slices.Contains(tuples, t) {
			continue
		}
		of, who := entity(t.entity), subject(t.subject)
		deleted, err := p.client.Data.Delete(ctx, &v1.DataDeleteRequest{
			TenantId: p.tenant,
			TupleFilter: &v1.TupleFilter{
				Entity:   &v1.EntityFilter{Type: of.Type, Ids: []string{of.Id}},
				Relation: t.relation,
				Subject:  &v1.SubjectFilter{Type: who.Type, Ids: []string{who.Id}, Relation: who.Relation},
			},
			AttributeFilter: &v1.AttributeFilter{},
		})
		if err != nil {
			return err
		}
		p.snapToken = deleted.SnapToken
	}
	if len(tuples) == 0 {
		return nil
	}
	return p.write(ctx, tuples, attributes)
}

// now goes with every question, for shares that end.
func now() *v1.Context {
	time := structpb.NewNumberValue(float64(time.Now().UnixMilli()))
	return &v1.Context{Data: &structpb.Struct{Fields: map[string]*structpb.Value{"now": time}}}
}

// What an agent may do isn't in Permify. AgentCan is the app checking it.

func (p *Permify) Can(ctx context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	if !who.AgentCan(action) {
		return false, nil
	}
	answer, err := p.client.Permission.Check(ctx, &v1.PermissionCheckRequest{
		TenantId:   p.tenant,
		Metadata:   &v1.PermissionCheckRequestMetadata{SnapToken: p.snapToken, Depth: 50},
		Entity:     entity(thing.String()),
		Permission: action,
		Subject:    subject("person:" + who.ID),
		Context:    now(),
	})
	return answer.GetCan() == v1.CheckResult_CHECK_RESULT_ALLOWED, err
}

func (p *Permify) Allowed(ctx context.Context, who app.Who, doc string) ([]string, error) {
	answer, err := p.client.Permission.SubjectPermission(ctx, &v1.PermissionSubjectPermissionRequest{
		TenantId: p.tenant,
		Metadata: &v1.PermissionSubjectPermissionRequestMetadata{SnapToken: p.snapToken, Depth: 50, OnlyPermission: true},
		Entity:   entity("doc:" + doc),
		Subject:  subject("person:" + who.ID),
		Context:  now(),
	})
	if err != nil {
		return nil, err
	}
	var allowed []string
	for action, result := range answer.Results {
		if result == v1.CheckResult_CHECK_RESULT_ALLOWED && who.AgentCan(action) {
			allowed = append(allowed, action)
		}
	}
	return allowed, nil
}

func (p *Permify) Docs(ctx context.Context, who app.Who) ([]string, error) {
	if !who.AgentCan("view") {
		return nil, nil
	}
	answer, err := p.client.Permission.LookupEntity(ctx, &v1.PermissionLookupEntityRequest{
		TenantId:   p.tenant,
		Metadata:   &v1.PermissionLookupEntityRequestMetadata{SnapToken: p.snapToken, Depth: 50},
		EntityType: "doc",
		Permission: "view",
		Subject:    subject("person:" + who.ID),
		Context:    now(),
		PageSize:   100,
	})
	return answer.GetEntityIds(), err
}

func (p *Permify) People(ctx context.Context, doc string) ([]string, error) {
	answer, err := p.client.Permission.LookupSubject(ctx, &v1.PermissionLookupSubjectRequest{
		TenantId:         p.tenant,
		Metadata:         &v1.PermissionLookupSubjectRequestMetadata{SnapToken: p.snapToken, Depth: 50},
		Entity:           entity("doc:" + doc),
		Permission:       "view",
		SubjectReference: &v1.RelationReference{Type: "person"},
		Context:          now(),
		PageSize:         100,
	})
	return answer.GetSubjectIds(), err
}
