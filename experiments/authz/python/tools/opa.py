from dataclasses import asdict
from typing import Any

import httpx
from sqlalchemy import text

import store
from authz import Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Folder, Person

# OPA's client on PyPI can't be installed next to Permify's. Its API is plain HTTP anyway.
opa = httpx.Client(base_url="http://127.0.0.1:55455")

# OPA writes SQL with the names from the policy, so it needs to know the columns behind them.
COLUMNS = store.camel({key: column.name for key, column in Doc.__table__.columns.items()})


def person(who: Who) -> dict[str, Any] | None:
    """OPA knows nothing about the app. Every question carries the person and the thing."""
    me = store.facts(who.id)
    if not me:
        return None
    asked: dict[str, Any] = {"user": store.camel(asdict(me))}
    if who.only is not None:
        asked["only"] = who.only
    return asked


def resource(thing: Thing) -> dict[str, Any]:
    def fields(table: type[store.Row], id: str) -> dict[str, Any]:
        row = store.get(table, id)
        return store.camel(row.fields()) if row else {}

    match thing.type:
        case "company":
            return {"company": {"id": thing.id}}
        case "folder":
            return {"folder": fields(Folder, thing.id)}
        case "doc":
            return {"docs": fields(Doc, thing.id)}
        case "comment":
            comment = fields(Comment, thing.id)
            return {"comment": comment, "docs": fields(Doc, comment.get("docId", ""))}


def ask(who: Who, thing: Thing) -> list[Any]:
    me = person(who)
    if not me:
        return []
    answer = opa.post(f"/v1/data/app/{thing.type}", json={"input": {**me, **resource(thing)}})
    return answer.raise_for_status().json()["result"]


class OPA(Authz):
    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        return action in ask(who, thing)

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        return ask(who, Thing("doc", doc))

    def docs(self, who: Who) -> list[str]:
        """OPA turns the rule into a where clause, and the app runs it."""
        me = person(who)
        if not me:
            return []
        answer = opa.post(
            "/v1/compile/app/list",
            headers={"accept": "application/vnd.opa.sql.postgresql+json"},
            json={
                "input": me,
                "unknowns": ["input.docs"],
                "options": {"targetSQLTableMappings": {"postgresql": {"docs": COLUMNS}}},
            },
        )
        # No query means nothing is allowed, an empty one means everything is.
        where = answer.raise_for_status().json().get("result", {}).get("query")
        if where is None:
            return []
        with store.engine.connect() as db:
            return [id for (id,) in db.execute(text(f"select id from docs {where}"))]

    def people(self, doc: str) -> list[str]:
        row = store.get(Doc, doc)
        people = store.in_company(Person, row.company_id) if row else []
        return [p.id for p in people if self.can(Who(p.id), "view", Thing("doc", doc))]


authz = OPA()
