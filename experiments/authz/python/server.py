import os
from datetime import datetime
from importlib import import_module
from typing import Annotated, Any

import uvicorn
from fastapi import Depends, FastAPI, Header, HTTPException, Request
from fastapi.responses import JSONResponse
from pydantic import BaseModel
from sqlalchemy import select

import store
from authz import DOC_ACTIONS, Action, Authz, Thing, Who
from store import Comment, Doc, Folder, Person, Role, RoleMember, Row, Share, Team, TeamMember

authz: Authz = import_module(f"tools.{os.environ['TOOL']}").authz
app = FastAPI(docs_url=None)  # It would take /docs.


def caller(x_user: Annotated[str, Header()] = "", x_only: Annotated[str, Header()] = "") -> Who:
    """Signing in isn't what this is about: the caller says who they are."""
    return Who(x_user, x_only.split(",") if x_only else None)


Caller = Annotated[Who, Depends(caller)]


def must(who: Who, action: Action, thing: Thing, seen: Thing | None = None) -> None:
    """404 when they can't see it at all, 403 when they can but can't do this."""
    if authz.can(who, action, thing):
        return
    raise HTTPException(403 if authz.can(who, "view", seen or thing) else 404)


def must_manage(who: Who, company_id: str) -> None:
    if authz.can(who, "manage", Thing("company", company_id)):
        return
    person = store.get(Person, who.id)
    raise HTTPException(403 if person and person.company_id == company_id else 404)


def found[T: Row](table: type[T], *key: str) -> T:
    row = store.get(table, *key)
    if row is None:
        raise HTTPException(404)
    return row


@app.post("/reset")
def reset():
    store.reset()
    authz.start()
    return {}


@app.get("/docs")
def list_docs(who: Caller):
    ids = authz.docs(who)
    with store.session() as db:
        docs = db.scalars(select(Doc).where(Doc.id.in_(ids)).order_by(Doc.id))
        return [{"id": doc.id, "title": doc.title} for doc in docs]


class NewDoc(BaseModel):
    id: str
    folder: str
    title: str


@app.post("/docs")
def add_doc(new: NewDoc, who: Caller):
    folder = found(Folder, new.folder)
    must(who, "add", Thing("folder", folder.id))
    doc = store.save(
        Doc(
            id=new.id,
            title=new.title,
            folder_id=folder.id,
            company_id=folder.company_id,
            author_id=who.id,
            status="draft",
            locked=False,
        )
    )
    authz.changed(None, doc)
    return doc.fields()


@app.get("/docs/{id}")
def get_doc(id: str, who: Caller):
    doc = found(Doc, id)
    must(who, "view", Thing("doc", id))
    can = authz.allowed(who, id)
    return {**doc.fields(), "can": [action for action in DOC_ACTIONS if action in can]}


def update(who: Who, id: str, action: Action, **values: Any):
    before = found(Doc, id)
    must(who, action, Thing("doc", id))
    after = store.save(Doc(**{**before.fields(), **values}))
    authz.changed(before, after)
    return after.fields()


class Title(BaseModel):
    title: str


@app.patch("/docs/{id}")
def edit_doc(id: str, change: Title, who: Caller):
    return update(who, id, "edit", title=change.title)


@app.post("/docs/{id}/publish")
def publish_doc(id: str, who: Caller):
    return update(who, id, "publish", status="published")


class Lock(BaseModel):
    locked: bool


@app.post("/docs/{id}/lock")
def lock_doc(id: str, change: Lock, who: Caller):
    return update(who, id, "lock", locked=change.locked)


@app.delete("/docs/{id}")
def delete_doc(id: str, who: Caller):
    doc = found(Doc, id)
    must(who, "delete", Thing("doc", id))
    with store.session() as db:
        comments = db.scalars(select(Comment).where(Comment.doc_id == id)).all()
        shares = db.scalars(select(Share).where(Share.thing == f"doc:{id}")).all()
    for row in [*comments, *shares, doc]:
        store.delete(row)
        authz.changed(row, None)
    return {}


@app.get("/docs/{id}/people")
def doc_people(id: str, who: Caller):
    found(Doc, id)
    must(who, "share", Thing("doc", id))
    return sorted(authz.people(id))


class NewShare(BaseModel):
    who: str
    role: str
    until: datetime | None = None


def add_share(who: Who, row: Doc | Folder, thing: Thing, new: NewShare):
    must(who, "share", thing)
    kind, _, id = new.who.partition(":")
    other = found(Team, id) if kind == "team" else found(Person, id)
    if other.company_id != row.company_id:
        raise HTTPException(404)
    before = store.get(Share, str(thing), new.who)
    after = store.save(Share(thing=str(thing), who=new.who, role=new.role, expires_at=new.until))
    authz.changed(before, after)
    return {}


def remove_share(who: Who, thing: Thing, shared_with: str):
    must(who, "share", thing)
    share = found(Share, str(thing), shared_with)
    store.delete(share)
    authz.changed(share, None)
    return {}


@app.post("/docs/{id}/shares")
def share_doc(id: str, new: NewShare, who: Caller):
    return add_share(who, found(Doc, id), Thing("doc", id), new)


@app.delete("/docs/{id}/shares/{shared_with}")
def unshare_doc(id: str, shared_with: str, who: Caller):
    found(Doc, id)
    return remove_share(who, Thing("doc", id), shared_with)


@app.post("/folders/{id}/shares")
def share_folder(id: str, new: NewShare, who: Caller):
    return add_share(who, found(Folder, id), Thing("folder", id), new)


@app.delete("/folders/{id}/shares/{shared_with}")
def unshare_folder(id: str, shared_with: str, who: Caller):
    found(Folder, id)
    return remove_share(who, Thing("folder", id), shared_with)


class NewComment(BaseModel):
    id: str
    body: str


@app.post("/docs/{id}/comments")
def add_comment(id: str, new: NewComment, who: Caller):
    found(Doc, id)
    must(who, "view", Thing("doc", id))
    comment = store.save(Comment(id=new.id, body=new.body, doc_id=id, author_id=who.id))
    authz.changed(None, comment)
    return comment.fields()


@app.delete("/comments/{id}")
def delete_comment(id: str, who: Caller):
    comment = found(Comment, id)
    must(who, "delete", Thing("comment", id), seen=Thing("doc", comment.doc_id))
    store.delete(comment)
    authz.changed(comment, None)
    return {}


class NewRole(BaseModel):
    id: str
    actions: list[str]


@app.post("/roles")
def add_role(new: NewRole, who: Caller):
    company_id = found(Person, who.id).company_id
    must_manage(who, company_id)
    role = store.save(Role(id=new.id, actions=new.actions, company_id=company_id))
    authz.changed(None, role)
    return role.fields()


class GiveRole(BaseModel):
    role: str


@app.post("/people/{id}/roles")
def give_role(id: str, give: GiveRole, who: Caller):
    person = found(Person, id)
    must_manage(who, person.company_id)
    role = found(Role, give.role)
    if role.company_id != person.company_id:
        raise HTTPException(404)
    authz.changed(None, store.save(RoleMember(role_id=role.id, person_id=id)))
    return {}


@app.delete("/people/{id}/roles/{role}")
def take_role(id: str, role: str, who: Caller):
    must_manage(who, found(Person, id).company_id)
    member = found(RoleMember, role, id)
    store.delete(member)
    authz.changed(member, None)
    return {}


class AddMember(BaseModel):
    person: str


@app.post("/teams/{id}/members")
def add_member(id: str, add: AddMember, who: Caller):
    team = found(Team, id)
    must_manage(who, team.company_id)
    if found(Person, add.person).company_id != team.company_id:
        raise HTTPException(404)
    authz.changed(None, store.save(TeamMember(team_id=id, person_id=add.person)))
    return {}


@app.delete("/teams/{id}/members/{person}")
def remove_member(id: str, person: str, who: Caller):
    must_manage(who, found(Team, id).company_id)
    member = found(TeamMember, id, person)
    store.delete(member)
    authz.changed(member, None)
    return {}


@app.exception_handler(Exception)
def failed(_request: Request, error: Exception):
    return JSONResponse({"error": str(error)}, 500)


if __name__ == "__main__":
    store.reset()
    authz.start()
    uvicorn.run(app, port=int(os.environ.get("PORT", "55400")), log_level="warning")
