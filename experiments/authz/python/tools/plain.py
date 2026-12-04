from sqlalchemy import ColumnElement, or_, select

import store
from authz import DOC_ACTIONS, Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Facts, Folder, Person


def can_folder(me: Facts, action: Action, folder: Folder) -> bool:
    if me.company_id != folder.company_id:
        return False
    if me.role == "admin" or folder.id in me.owns:
        return True
    if action == "share":
        return False
    return folder.id in me.edits_folders or (action == "view" and folder.id in me.views_folders)


def can_doc(me: Facts, action: Action, doc: Doc) -> bool:
    author = doc.author_id == me.id
    if me.company_id != doc.company_id:
        return False
    if doc.locked and action in ("edit", "delete"):
        return False
    if action == "publish" and author:
        return False
    if me.role == "admin" or action in me.actions:
        return True

    owner = doc.folder_id in me.owns
    editor = doc.id in me.edits_docs or doc.folder_id in me.edits_folders
    viewer = doc.id in me.views_docs or doc.folder_id in me.views_folders
    match action:
        case "view":
            published = doc.status == "published" and me.role == "member"
            return author or owner or editor or viewer or published
        case "edit":
            return author or owner or editor
        case "share":
            return author or owner
        case "delete":
            return author
    return False


def visible(me: Facts) -> ColumnElement[bool]:
    """The same rule as `can_doc` for "view", written again for the database."""
    mine = Doc.company_id == me.company_id
    if me.role == "admin" or "view" in me.actions:
        return mine
    ways = [
        Doc.author_id == me.id,
        Doc.folder_id.in_(me.owns + me.edits_folders + me.views_folders),
        Doc.id.in_(me.edits_docs + me.views_docs),
    ]
    if me.role == "member":
        ways.append(Doc.status == "published")
    return mine & or_(*ways)


class Plain(Authz):
    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        me = store.facts(who.id)
        if not me or not who.agent_can(action):
            return False
        match thing.type:
            case "company":
                return me.company_id == thing.id and me.role == "admin"
            case "folder":
                folder = store.get(Folder, thing.id)
                return folder is not None and can_folder(me, action, folder)
            case "doc":
                doc = store.get(Doc, thing.id)
                return doc is not None and can_doc(me, action, doc)
            case "comment":
                comment = store.get(Comment, thing.id)
                doc = comment and store.get(Doc, comment.doc_id)
                if not comment or not doc:
                    return False
                return comment.author_id == me.id or can_doc(me, "edit", doc)

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        me, row = store.facts(who.id), store.get(Doc, doc)
        if not me or not row:
            return []
        return [a for a in DOC_ACTIONS if who.agent_can(a) and can_doc(me, a, row)]

    def docs(self, who: Who) -> list[str]:
        me = store.facts(who.id)
        if not me or not who.agent_can("view"):
            return []
        with store.session() as db:
            return list(db.scalars(select(Doc.id).where(visible(me))))

    def people(self, doc: str) -> list[str]:
        row = store.get(Doc, doc)
        people = store.in_company(Person, row.company_id) if row else []
        return [p.id for p in people if self.can(Who(p.id), "view", Thing("doc", doc))]


authz = Plain()
