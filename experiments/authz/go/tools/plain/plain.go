package plain

import (
	"context"
	"slices"

	"authz-experiments/app"
)

type Plain struct{ app.KeepsNothing }

func New() (app.Authz, error) { return Plain{}, nil }

func canFolder(me *app.Facts, action string, folder *app.Folder) bool {
	switch {
	case me.CompanyID != folder.CompanyID:
		return false
	case me.Role == "admin" || slices.Contains(me.Owns, folder.ID):
		return true
	case action == "share":
		return false
	case slices.Contains(me.EditsFolders, folder.ID):
		return true
	default:
		return action == "view" && slices.Contains(me.ViewsFolders, folder.ID)
	}
}

func canDoc(me *app.Facts, action string, doc *app.Doc) bool {
	author := doc.AuthorID == me.ID
	switch {
	case me.CompanyID != doc.CompanyID:
		return false
	case doc.Locked && (action == "edit" || action == "delete"):
		return false
	case action == "publish" && author:
		return false
	case me.Role == "admin" || slices.Contains(me.Actions, action):
		return true
	}

	owner := slices.Contains(me.Owns, doc.FolderID)
	editor := slices.Contains(me.EditsDocs, doc.ID) || slices.Contains(me.EditsFolders, doc.FolderID)
	viewer := slices.Contains(me.ViewsDocs, doc.ID) || slices.Contains(me.ViewsFolders, doc.FolderID)
	switch action {
	case "view":
		return author || owner || editor || viewer || (doc.Status == "published" && me.Role == "member")
	case "edit":
		return author || owner || editor
	case "share":
		return author || owner
	case "delete":
		return author
	}
	return false
}

func (p Plain) Can(ctx context.Context, who app.Who, action string, thing app.Thing) (bool, error) {
	me, err := app.GetFacts(ctx, who.ID)
	if err != nil || me == nil || !who.AgentCan(action) {
		return false, err
	}
	switch thing.Type {
	case "company":
		return me.CompanyID == thing.ID && me.Role == "admin", nil
	case "folder":
		folder, err := app.GetFolder(ctx, thing.ID)
		return folder != nil && canFolder(me, action, folder), err
	case "doc":
		doc, err := app.GetDoc(ctx, thing.ID)
		return doc != nil && canDoc(me, action, doc), err
	default:
		comment, doc, err := app.GetComment(ctx, thing.ID)
		return doc != nil && (comment.AuthorID == me.ID || canDoc(me, "edit", doc)), err
	}
}

func (p Plain) Allowed(ctx context.Context, who app.Who, id string) ([]string, error) {
	me, err := app.GetFacts(ctx, who.ID)
	if err != nil || me == nil {
		return nil, err
	}
	doc, err := app.GetDoc(ctx, id)
	if err != nil || doc == nil {
		return nil, err
	}
	var allowed []string
	for _, action := range app.DocActions {
		if who.AgentCan(action) && canDoc(me, action, doc) {
			allowed = append(allowed, action)
		}
	}
	return allowed, nil
}

// Docs is the same rule as canDoc for "view", written again for the database.
func (p Plain) Docs(ctx context.Context, who app.Who) ([]string, error) {
	me, err := app.GetFacts(ctx, who.ID)
	if err != nil || me == nil || !who.AgentCan("view") {
		return nil, err
	}
	everything := me.Role == "admin" || slices.Contains(me.Actions, "view")
	return app.IDs(ctx, `
		select id from docs
		where company_id = $1 and (
			$2
			or author_id = $3
			or folder_id = any ($4)
			or id = any ($5)
			or (status = 'published' and $6)
		)
	`, me.CompanyID, everything, me.ID,
		slices.Concat(me.Owns, me.EditsFolders, me.ViewsFolders),
		slices.Concat(me.EditsDocs, me.ViewsDocs),
		me.Role == "member")
}

func (p Plain) People(ctx context.Context, doc string) ([]string, error) {
	people, err := app.Colleagues(ctx, doc)
	if err != nil {
		return nil, err
	}
	return app.Filter(people, func(id string) (bool, error) {
		return p.Can(ctx, app.Who{ID: id}, "view", app.Thing{Type: "doc", ID: doc})
	})
}
