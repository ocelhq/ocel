package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Person struct {
	ID        string `json:"id"`
	CompanyID string `json:"companyId"`
	Role      string `json:"role"`
}
type Team struct {
	ID        string `json:"id"`
	CompanyID string `json:"companyId"`
}
type TeamMember struct {
	TeamID   string `json:"teamId"`
	PersonID string `json:"personId"`
}
type Folder struct {
	ID        string  `json:"id"`
	CompanyID string  `json:"companyId"`
	ParentID  *string `json:"parentId"`
	OwnerID   string  `json:"ownerId"`
}
type Doc struct {
	ID        string `json:"id"`
	CompanyID string `json:"companyId"`
	FolderID  string `json:"folderId"`
	AuthorID  string `json:"authorId"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Locked    bool   `json:"locked"`
}
type Comment struct {
	ID       string `json:"id"`
	DocID    string `json:"docId"`
	AuthorID string `json:"authorId"`
	Body     string `json:"body"`
}
type Share struct {
	Thing     string     `json:"thing"`
	Who       string     `json:"who"`
	Role      string     `json:"role"`
	ExpiresAt *time.Time `json:"expiresAt"`
}
type Role struct {
	ID        string   `json:"id"`
	CompanyID string   `json:"companyId"`
	Actions   []string `json:"actions"`
}
type RoleMember struct {
	RoleID   string `json:"roleId"`
	PersonID string `json:"personId"`
}

// Row is a Person, Team, TeamMember, Folder, Doc, Comment, Share, Role, RoleMember or nil.
type Row any

var DB *pgxpool.Pool

func Open(ctx context.Context, tool string) error {
	server := "postgres://postgres:postgres@127.0.0.1:55450"
	if url := os.Getenv("POSTGRES"); url != "" {
		server = url
	}
	name := "authz_go_" + tool
	admin, err := pgx.Connect(ctx, server+"/postgres")
	if err != nil {
		return err
	}
	defer func() { _ = admin.Close(ctx) }()
	var exists bool
	found := "select exists (select from pg_database where datname = $1)"
	if err := admin.QueryRow(ctx, found, name).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := admin.Exec(ctx, "create database "+name); err != nil {
			return err
		}
	}
	DB, err = pgxpool.New(ctx, server+"/"+name)
	return err
}

func Reset(ctx context.Context) error {
	for _, name := range []string{"schema", "seed"} {
		sql, err := os.ReadFile("../app/" + name + ".sql")
		if err != nil {
			return err
		}
		if _, err := DB.Exec(ctx, string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
			return err
		}
	}
	return nil
}

func All[T any](ctx context.Context, sql string, args ...any) ([]T, error) {
	rows, err := DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByNameLax[T])
}

// One is nil when there is no such row.
func One[T any](ctx context.Context, sql string, args ...any) (*T, error) {
	rows, err := DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	row, err := pgx.CollectExactlyOneRow(rows, pgx.RowToAddrOfStructByNameLax[T])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return row, err
}

func IDs(ctx context.Context, sql string, args ...any) ([]string, error) {
	rows, err := DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func GetPerson(ctx context.Context, id string) (*Person, error) {
	return One[Person](ctx, "select * from people where id = $1", id)
}

func GetFolder(ctx context.Context, id string) (*Folder, error) {
	return One[Folder](ctx, "select * from folders where id = $1", id)
}

func GetDoc(ctx context.Context, id string) (*Doc, error) {
	return One[Doc](ctx, "select * from docs where id = $1", id)
}

// GetComment returns the comment and the doc it's on, or nils.
func GetComment(ctx context.Context, id string) (*Comment, *Doc, error) {
	comment, err := One[Comment](ctx, "select * from comments where id = $1", id)
	if err != nil || comment == nil {
		return nil, nil, err
	}
	doc, err := GetDoc(ctx, comment.DocID)
	return comment, doc, err
}

// Everything is every row, for tools that keep their own copy.
func Everything(ctx context.Context) ([]Row, error) {
	var rows []Row
	return rows, errors.Join(
		add[Person](ctx, &rows, "people"),
		add[Team](ctx, &rows, "teams"),
		add[TeamMember](ctx, &rows, "team_members"),
		add[Folder](ctx, &rows, "folders"),
		add[Doc](ctx, &rows, "docs"),
		add[Comment](ctx, &rows, "comments"),
		add[Share](ctx, &rows, "shares"),
		add[Role](ctx, &rows, "roles"),
		add[RoleMember](ctx, &rows, "role_members"),
	)
}

func add[T any](ctx context.Context, rows *[]Row, table string) error {
	found, err := All[T](ctx, "select * from "+table)
	for _, row := range found {
		*rows = append(*rows, row)
	}
	return err
}

type Facts struct {
	Person
	// Actions are doc actions from roles the company made.
	Actions []string `json:"actions"`
	// Owns and the two after it are folders, with every folder inside them.
	Owns         []string `json:"owns"`
	EditsFolders []string `json:"editsFolders"`
	ViewsFolders []string `json:"viewsFolders"`
	EditsDocs    []string `json:"editsDocs"`
	ViewsDocs    []string `json:"viewsDocs"`
}

// GetFacts is what someone holds, for tools that don't store it. Teams, nesting and end dates are
// worked out here. It is nil when there is no such person.
func GetFacts(ctx context.Context, id string) (*Facts, error) {
	return One[Facts](ctx, `
		with recursive held as (
			select thing, role from shares
			where (who = 'person:' || $1
					or who in (select 'team:' || team_id from team_members where person_id = $1))
				and (expires_at is null or expires_at > now())
		), tree as (
			select id, 'owner' as role from folders where owner_id = $1
			union
			select substr(thing, 8), role from held where thing like 'folder:%'
			union
			select folders.id, tree.role from folders join tree on folders.parent_id = tree.id
		)
		select people.*,
			array(
				select distinct action from role_members join roles on roles.id = role_id, unnest(actions) as action
				where person_id = $1
			) as actions,
			array(select id from tree where role = 'owner') as owns,
			array(select id from tree where role = 'editor') as edits_folders,
			array(select id from tree where role = 'viewer') as views_folders,
			array(select substr(thing, 5) from held where thing like 'doc:%' and role = 'editor') as edits_docs,
			array(select substr(thing, 5) from held where thing like 'doc:%' and role = 'viewer') as views_docs
		from people where id = $1
	`, id)
}

type Held struct {
	Teams  []string
	Shares []Share
	Owns   []string
	Roles  []Role
}

// GetHeld is what someone was given, as the rows say it. Nesting is left to the tool, end dates
// are not.
func GetHeld(ctx context.Context, id string) (Held, error) {
	var held Held
	var err [4]error
	held.Teams, err[0] = IDs(ctx, "select team_id from team_members where person_id = $1", id)
	held.Shares, err[1] = All[Share](ctx, `
		select * from shares
		where (who = 'person:' || $1
				or who in (select 'team:' || team_id from team_members where person_id = $1))
			and (expires_at is null or expires_at > now())
	`, id)
	held.Owns, err[2] = IDs(ctx, "select id from folders where owner_id = $1", id)
	held.Roles, err[3] = All[Role](ctx, `
		select roles.* from roles join role_members on role_id = roles.id where person_id = $1
	`, id)
	return held, errors.Join(err[:]...)
}

// Colleagues is everyone in the doc's company, for tools that can't work out who can see it.
func Colleagues(ctx context.Context, doc string) ([]string, error) {
	return IDs(ctx, `
		select people.id from people join docs on docs.company_id = people.company_id where docs.id = $1
	`, doc)
}

// CompanyDocs is every doc in the person's company, for tools that can't work out which they see.
func CompanyDocs(ctx context.Context, person string) ([]Doc, error) {
	return All[Doc](ctx, `
		select docs.* from docs join people on docs.company_id = people.company_id where people.id = $1
	`, person)
}

func DocIDs(docs []Doc) []string {
	ids := make([]string, len(docs))
	for i, doc := range docs {
		ids[i] = doc.ID
	}
	return ids
}

// Policy reads a file from the folder every language shares.
func Policy(name string) string {
	text, err := os.ReadFile("../policies/" + name)
	if err != nil {
		panic(fmt.Errorf("read policy: %w", err))
	}
	return string(text)
}
