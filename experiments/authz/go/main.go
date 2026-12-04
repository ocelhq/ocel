package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"authz-experiments/app"
	"authz-experiments/tools/casbin"
	"authz-experiments/tools/cedar"
	"authz-experiments/tools/cerbos"
	"authz-experiments/tools/opa"
	"authz-experiments/tools/openfga"
	"authz-experiments/tools/oso"
	"authz-experiments/tools/permify"
	"authz-experiments/tools/plain"
	"authz-experiments/tools/spicedb"
)

var tools = map[string]func() (app.Authz, error){
	"casbin":  casbin.New,
	"cedar":   cedar.New,
	"cerbos":  cerbos.New,
	"opa":     opa.New,
	"openfga": openfga.New,
	"oso":     oso.New,
	"permify": permify.New,
	"plain":   plain.New,
	"spicedb": spicedb.New,
}

var authz app.Authz

type refused int

func (status refused) Error() string { return http.StatusText(int(status)) }

// must is 404 when they can't see it at all, 403 when they can but can't do this.
func must(ctx context.Context, who app.Who, action string, thing, seen app.Thing) error {
	can, err := authz.Can(ctx, who, action, thing)
	if err != nil || can {
		return err
	}
	sees, err := authz.Can(ctx, who, "view", seen)
	if err != nil {
		return err
	}
	if sees {
		return refused(http.StatusForbidden)
	}
	return refused(http.StatusNotFound)
}

func mustManage(ctx context.Context, who app.Who, company string) error {
	can, err := authz.Can(ctx, who, "manage", app.Thing{Type: "company", ID: company})
	if err != nil || can {
		return err
	}
	me, err := app.GetPerson(ctx, who.ID)
	if err != nil {
		return err
	}
	if me != nil && me.CompanyID == company {
		return refused(http.StatusForbidden)
	}
	return refused(http.StatusNotFound)
}

func found[T any](row *T, err error) (*T, error) {
	if err == nil && row == nil {
		return nil, refused(http.StatusNotFound)
	}
	return row, err
}

func body[T any](r *http.Request) (T, error) {
	var value T
	return value, json.NewDecoder(r.Body).Decode(&value)
}

type none struct{}

type handler func(ctx context.Context, who app.Who, r *http.Request) (any, error)

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Signing in isn't what this is about: the caller says who they are.
	who := app.Who{ID: r.Header.Get("x-user")}
	if only := r.Header.Get("x-only"); only != "" {
		who.Only = strings.Split(only, ",")
	}
	answer, err := h(r.Context(), who, r)
	status := http.StatusOK
	if err != nil {
		status = http.StatusInternalServerError
		if not := refused(0); errors.As(err, &not) {
			status = int(not)
		} else {
			log.Print(r.Method, " ", r.URL, ": ", err)
		}
		answer = map[string]string{"error": err.Error()}
	}
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(answer)
}

func reset(ctx context.Context, _ app.Who, _ *http.Request) (any, error) {
	return none{}, errors.Join(app.Reset(ctx), authz.Start(ctx))
}

func listDocs(ctx context.Context, who app.Who, _ *http.Request) (any, error) {
	ids, err := authz.Docs(ctx, who)
	if err != nil {
		return nil, err
	}
	docs, err := app.All[app.Doc](ctx, "select * from docs where id = any ($1) order by id", ids)
	return append([]app.Doc{}, docs...), err
}

func addDoc(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	input, err := body[struct{ ID, Folder, Title string }](r)
	if err != nil {
		return nil, err
	}
	folder, err := found(app.GetFolder(ctx, input.Folder))
	if err != nil {
		return nil, err
	}
	thing := app.Thing{Type: "folder", ID: folder.ID}
	if err := must(ctx, who, "add", thing, thing); err != nil {
		return nil, err
	}
	doc, err := app.One[app.Doc](ctx, `
		insert into docs (id, title, folder_id, company_id, author_id) values ($1, $2, $3, $4, $5) returning *
	`, input.ID, input.Title, folder.ID, folder.CompanyID, who.ID)
	if err != nil {
		return nil, err
	}
	return doc, authz.Changed(ctx, nil, *doc)
}

// docFor is the doc in the path, when they may do the action to it.
func docFor(ctx context.Context, who app.Who, action string, r *http.Request) (*app.Doc, error) {
	doc, err := found(app.GetDoc(ctx, r.PathValue("id")))
	if err != nil {
		return nil, err
	}
	thing := app.Thing{Type: "doc", ID: doc.ID}
	return doc, must(ctx, who, action, thing, thing)
}

func getDoc(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	doc, err := docFor(ctx, who, "view", r)
	if err != nil {
		return nil, err
	}
	allowed, err := authz.Allowed(ctx, who, doc.ID)
	can := []string{}
	for _, action := range app.DocActions {
		if slices.Contains(allowed, action) {
			can = append(can, action)
		}
	}
	return struct {
		app.Doc
		Can []string `json:"can"`
	}{*doc, can}, err
}

func update(action, set string, value func(*http.Request) (any, error)) handler {
	return func(ctx context.Context, who app.Who, r *http.Request) (any, error) {
		before, err := docFor(ctx, who, action, r)
		if err != nil {
			return nil, err
		}
		to, err := value(r)
		if err != nil {
			return nil, err
		}
		sql := "update docs set " + set + " = $2 where id = $1 returning *"
		after, err := app.One[app.Doc](ctx, sql, before.ID, to)
		if err != nil {
			return nil, err
		}
		return after, authz.Changed(ctx, *before, *after)
	}
}

func deleteDoc(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	doc, err := docFor(ctx, who, "delete", r)
	if err != nil {
		return nil, err
	}
	var gone []app.Row
	comments, err := app.All[app.Comment](ctx, "delete from comments where doc_id = $1 returning *", doc.ID)
	if err != nil {
		return nil, err
	}
	for _, comment := range comments {
		gone = append(gone, comment)
	}
	shares, err := app.All[app.Share](ctx, "delete from shares where thing = 'doc:' || $1 returning *", doc.ID)
	if err != nil {
		return nil, err
	}
	for _, share := range shares {
		gone = append(gone, share)
	}
	if _, err := app.DB.Exec(ctx, "delete from docs where id = $1", doc.ID); err != nil {
		return nil, err
	}
	for _, row := range append(gone, *doc) {
		if err := authz.Changed(ctx, row, nil); err != nil {
			return nil, err
		}
	}
	return none{}, nil
}

func docPeople(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	doc, err := docFor(ctx, who, "share", r)
	if err != nil {
		return nil, err
	}
	people, err := authz.People(ctx, doc.ID)
	slices.Sort(people)
	return people, err
}

// shareable is the doc or folder in the path, when they may share it, and the company it's in.
func shareable(ctx context.Context, who app.Who, kind string, r *http.Request) (app.Thing, string, error) {
	thing := app.Thing{Type: kind, ID: r.PathValue("id")}
	row, err := found(app.One[app.Team](ctx, "select id, company_id from "+kind+"s where id = $1", thing.ID))
	if err != nil {
		return thing, "", err
	}
	return thing, row.CompanyID, must(ctx, who, "share", thing, thing)
}

const getShare = "select * from shares where thing = $1 and who = $2"

func share(kind string) handler {
	return func(ctx context.Context, who app.Who, r *http.Request) (any, error) {
		thing, company, err := shareable(ctx, who, kind, r)
		if err != nil {
			return nil, err
		}
		input, err := body[struct {
			Who, Role string
			Until     *time.Time
		}](r)
		if err != nil {
			return nil, err
		}
		kind, id, _ := strings.Cut(input.Who, ":")
		table := map[string]string{"team": "teams", "person": "people"}[kind]
		if err := inCompany(ctx, table, id, company); err != nil {
			return nil, err
		}
		var before app.Row
		if old, err := app.One[app.Share](ctx, getShare, thing.String(), input.Who); err != nil {
			return nil, err
		} else if old != nil {
			before = *old
		}
		after, err := app.One[app.Share](ctx, `
			insert into shares (thing, who, role, expires_at) values ($1, $2, $3, $4)
			on conflict (thing, who) do update set role = excluded.role, expires_at = excluded.expires_at
			returning *
		`, thing.String(), input.Who, input.Role, input.Until)
		if err != nil {
			return nil, err
		}
		return none{}, authz.Changed(ctx, before, *after)
	}
}

func unshare(kind string) handler {
	return func(ctx context.Context, who app.Who, r *http.Request) (any, error) {
		thing, _, err := shareable(ctx, who, kind, r)
		if err != nil {
			return nil, err
		}
		gone, err := found(app.One[app.Share](ctx,
			"delete from shares where thing = $1 and who = $2 returning *", thing.String(), r.PathValue("who")))
		if err != nil {
			return nil, err
		}
		return none{}, authz.Changed(ctx, *gone, nil)
	}
}

func addComment(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	doc, err := docFor(ctx, who, "view", r)
	if err != nil {
		return nil, err
	}
	input, err := body[struct{ ID, Body string }](r)
	if err != nil {
		return nil, err
	}
	comment, err := app.One[app.Comment](ctx,
		"insert into comments (id, body, doc_id, author_id) values ($1, $2, $3, $4) returning *",
		input.ID, input.Body, doc.ID, who.ID)
	if err != nil {
		return nil, err
	}
	return comment, authz.Changed(ctx, nil, *comment)
}

func deleteComment(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	comment, _, err := app.GetComment(ctx, r.PathValue("id"))
	if comment, err = found(comment, err); err != nil {
		return nil, err
	}
	thing, doc := app.Thing{Type: "comment", ID: comment.ID}, app.Thing{Type: "doc", ID: comment.DocID}
	if err := must(ctx, who, "delete", thing, doc); err != nil {
		return nil, err
	}
	if _, err := app.DB.Exec(ctx, "delete from comments where id = $1", comment.ID); err != nil {
		return nil, err
	}
	return none{}, authz.Changed(ctx, *comment, nil)
}

func addRole(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	me, err := found(app.GetPerson(ctx, who.ID))
	if err != nil {
		return nil, err
	}
	if err := mustManage(ctx, who, me.CompanyID); err != nil {
		return nil, err
	}
	input, err := body[app.Role](r)
	if err != nil {
		return nil, err
	}
	role, err := app.One[app.Role](ctx, "insert into roles (id, actions, company_id) values ($1, $2, $3) returning *",
		input.ID, input.Actions, me.CompanyID)
	if err != nil {
		return nil, err
	}
	return role, authz.Changed(ctx, nil, *role)
}

// inCompany is 404 unless the row is in the company.
func inCompany(ctx context.Context, table, id, company string) error {
	_, err := found(app.One[app.Team](ctx, "select id, company_id from "+table+" where id = $1 and company_id = $2", id, company))
	return err
}

func giveRole(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	person, err := found(app.GetPerson(ctx, r.PathValue("id")))
	if err != nil {
		return nil, err
	}
	if err := mustManage(ctx, who, person.CompanyID); err != nil {
		return nil, err
	}
	input, err := body[struct{ Role string }](r)
	if err != nil {
		return nil, err
	}
	if err := inCompany(ctx, "roles", input.Role, person.CompanyID); err != nil {
		return nil, err
	}
	member := app.RoleMember{RoleID: input.Role, PersonID: person.ID}
	if _, err := app.DB.Exec(ctx, "insert into role_members (role_id, person_id) values ($1, $2)", member.RoleID, member.PersonID); err != nil {
		return nil, err
	}
	return none{}, authz.Changed(ctx, nil, member)
}

func takeRole(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	person, err := found(app.GetPerson(ctx, r.PathValue("id")))
	if err != nil {
		return nil, err
	}
	if err := mustManage(ctx, who, person.CompanyID); err != nil {
		return nil, err
	}
	gone, err := found(app.One[app.RoleMember](ctx,
		"delete from role_members where role_id = $1 and person_id = $2 returning *", r.PathValue("role"), person.ID))
	if err != nil {
		return nil, err
	}
	return none{}, authz.Changed(ctx, *gone, nil)
}

func addMember(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	team, err := found(app.One[app.Team](ctx, "select * from teams where id = $1", r.PathValue("id")))
	if err != nil {
		return nil, err
	}
	if err := mustManage(ctx, who, team.CompanyID); err != nil {
		return nil, err
	}
	input, err := body[struct{ Person string }](r)
	if err != nil {
		return nil, err
	}
	if err := inCompany(ctx, "people", input.Person, team.CompanyID); err != nil {
		return nil, err
	}
	member := app.TeamMember{TeamID: team.ID, PersonID: input.Person}
	if _, err := app.DB.Exec(ctx, "insert into team_members (team_id, person_id) values ($1, $2)", member.TeamID, member.PersonID); err != nil {
		return nil, err
	}
	return none{}, authz.Changed(ctx, nil, member)
}

func removeMember(ctx context.Context, who app.Who, r *http.Request) (any, error) {
	team, err := found(app.One[app.Team](ctx, "select * from teams where id = $1", r.PathValue("id")))
	if err != nil {
		return nil, err
	}
	if err := mustManage(ctx, who, team.CompanyID); err != nil {
		return nil, err
	}
	gone, err := found(app.One[app.TeamMember](ctx,
		"delete from team_members where team_id = $1 and person_id = $2 returning *", team.ID, r.PathValue("person")))
	if err != nil {
		return nil, err
	}
	return none{}, authz.Changed(ctx, *gone, nil)
}

func run(ctx context.Context) error {
	tool := os.Getenv("TOOL")
	if err := app.Open(ctx, tool); err != nil {
		return err
	}
	if err := app.Reset(ctx); err != nil {
		return err
	}
	var err error
	if authz, err = tools[tool](); err != nil {
		return err
	}
	if err := authz.Start(ctx); err != nil {
		return err
	}

	title := func(r *http.Request) (any, error) {
		input, err := body[struct{ Title string }](r)
		return input.Title, err
	}
	published := func(*http.Request) (any, error) { return "published", nil }
	locked := func(r *http.Request) (any, error) {
		input, err := body[struct{ Locked bool }](r)
		return input.Locked, err
	}
	for route, handle := range map[string]handler{
		"POST /reset":                         reset,
		"GET /docs":                           listDocs,
		"POST /docs":                          addDoc,
		"GET /docs/{id}":                      getDoc,
		"PATCH /docs/{id}":                    update("edit", "title", title),
		"POST /docs/{id}/publish":             update("publish", "status", published),
		"POST /docs/{id}/lock":                update("lock", "locked", locked),
		"DELETE /docs/{id}":                   deleteDoc,
		"GET /docs/{id}/people":               docPeople,
		"POST /docs/{id}/shares":              share("doc"),
		"DELETE /docs/{id}/shares/{who}":      unshare("doc"),
		"POST /folders/{id}/shares":           share("folder"),
		"DELETE /folders/{id}/shares/{who}":   unshare("folder"),
		"POST /docs/{id}/comments":            addComment,
		"DELETE /comments/{id}":               deleteComment,
		"POST /roles":                         addRole,
		"POST /people/{id}/roles":             giveRole,
		"DELETE /people/{id}/roles/{role}":    takeRole,
		"POST /teams/{id}/members":            addMember,
		"DELETE /teams/{id}/members/{person}": removeMember,
	} {
		http.Handle(route, handle)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "55400"
	}
	return http.ListenAndServe("127.0.0.1:"+port, nil)
}

func main() {
	log.Fatal(run(context.Background()))
}
