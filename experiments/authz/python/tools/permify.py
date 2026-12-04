import time
from pathlib import Path
from typing import Any

import permify
from permify.models import (
    CheckBody,
    DataDeleteBody,
    DataWriteBody,
    LookupEntityBody,
    LookupSubjectBody,
    SchemaWriteBody,
    SubjectPermissionBody,
    TenantCreateRequest,
)

import store
from authz import DOC_ACTIONS, Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Folder, Person, Role, RoleMember, Row, Share, TeamMember

SCHEMA = Path(__file__).parents[2] / "policies/permify/schema.perm"
ALLOWED = permify.CheckResult.CHECK_RESULT_ALLOWED

# (entity, relation, subject) as in doc:roadmap viewer team:design#member
Tuple = tuple[str, str, str]
Attribute = tuple[str, str, bool | float]


def data(row: Row | None) -> tuple[list[Tuple], list[Attribute]]:
    match row:
        case Person(id=id, company_id=company, role=role) if role != "guest":
            return [(f"company:{company}", role, f"person:{id}")], []
        case TeamMember(team_id=team, person_id=person):
            return [(f"team:{team}", "member", f"person:{person}")], []
        case Folder(id=id, company_id=company, parent_id=parent, owner_id=owner):
            tuples = [
                (f"folder:{id}", "company", f"company:{company}"),
                (f"folder:{id}", "owner", f"person:{owner}"),
            ]
            if parent:
                tuples.append((f"folder:{id}", "parent", f"folder:{parent}"))
            return tuples, []
        case Doc(id=id, company_id=company, folder_id=folder, author_id=author):
            tuples = [
                (f"doc:{id}", "company", f"company:{company}"),
                (f"doc:{id}", "folder", f"folder:{folder}"),
                (f"doc:{id}", "author", f"person:{author}"),
            ]
            if row.status == "published":
                tuples.append((f"doc:{id}", "published", f"company:{company}"))
            return tuples, [(f"doc:{id}", "locked", row.locked)]
        case Comment(id=id, doc_id=doc, author_id=author):
            return [
                (f"comment:{id}", "doc", f"doc:{doc}"),
                (f"comment:{id}", "author", f"person:{author}"),
            ], []
        case Share(thing=thing, who=who, role=role, expires_at=until):
            person = f"{who}#member" if who.startswith("team:") else who
            if not until:
                return [(thing, role, person)], []
            share = f"share:{thing}-{who}".replace(":", "_").replace("_", ":", 1)
            return (
                [(thing, f"{role}_until", share), (share, "with", person)],
                [(share, "until", until.timestamp() * 1000)],
            )
        case Role(id=id, company_id=company, actions=actions):
            return [(f"company:{company}", f"can_{a}", f"role:{id}#member") for a in actions], []
        case RoleMember(role_id=role, person_id=person):
            return [(f"role:{role}", "member", f"person:{person}")], []
    return [], []


def entity(ref: str) -> dict[str, Any]:
    type_, _, id = ref.partition(":")
    return {"type": type_, "id": id}


def subject(ref: str) -> dict[str, Any]:
    of, _, relation = ref.partition("#")
    return {**entity(of), "relation": relation}


def value(value: bool | float) -> dict[str, Any]:
    kind = "BooleanValue" if isinstance(value, bool) else "DoubleValue"
    return {"@type": f"type.googleapis.com/base.v1.{kind}", "data": value}


class Permify(Authz):
    api = permify.ApiClient(permify.Configuration(host="http://127.0.0.1:55457"))
    permissions = permify.PermissionApi(api)
    rows = permify.DataApi(api)
    tenant: str
    snap_token = ""
    """Sending back the token of the last write is what makes a check see it."""

    def start(self) -> None:
        self.tenant = f"docs-{time.time_ns()}"
        tenants = permify.TenancyApi(self.api)
        tenants.tenants_create(TenantCreateRequest(id=self.tenant, name="docs"))
        schema = SchemaWriteBody(var_schema=SCHEMA.read_text())
        permify.SchemaApi(self.api).schemas_write(self.tenant, schema)
        all_ = [data(row) for row in store.everything()]
        self.write(
            [t for tuples, _ in all_ for t in tuples], [a for _, found in all_ for a in found]
        )

    def write(self, tuples: list[Tuple], attributes: list[Attribute]) -> None:
        body = {
            "metadata": {"schema_version": ""},
            "tuples": [
                {"entity": entity(of), "relation": relation, "subject": subject(who)}
                for of, relation, who in tuples
            ],
            "attributes": [
                {"entity": entity(of), "attribute": name, "value": value(is_)}
                for of, name, is_ in attributes
            ],
        }
        written = self.rows.data_write(self.tenant, DataWriteBody.from_dict(body))
        self.snap_token = written.snap_token or ""

    def remove(self, of: str, relation: str, who: str) -> None:
        one, them = entity(of), subject(who)
        body = {
            "tuple_filter": {
                "entity": {"type": one["type"], "ids": [one["id"]]},
                "relation": relation,
                "subject": {
                    "type": them["type"],
                    "ids": [them["id"]],
                    "relation": them["relation"],
                },
            },
            "attribute_filter": {},
        }
        deleted = self.rows.data_delete(self.tenant, DataDeleteBody.from_dict(body))
        self.snap_token = deleted.snap_token or ""

    def changed(self, before: Row | None, after: Row | None) -> None:
        (old, _), (now, attributes) = data(before), data(after)
        for tuple_ in old:
            if tuple_ not in now:
                self.remove(*tuple_)
        if now:
            self.write(now, attributes)

    def question(self, **rest: Any) -> dict[str, Any]:
        return {
            "metadata": {"schema_version": "", "snap_token": self.snap_token, "depth": 50},
            "context": {"data": {"now": time.time() * 1000}},
            **rest,
        }

    # What an agent may do isn't in Permify. `who.agent_can` is the app checking it.

    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        if not who.agent_can(action):
            return False
        asked = self.question(
            entity=entity(str(thing)), permission=action, subject=subject(f"person:{who.id}")
        )
        answer = self.permissions.permissions_check(self.tenant, CheckBody.from_dict(asked))
        return answer.can == ALLOWED

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        asked = self.question(entity=entity(f"doc:{doc}"), subject=subject(f"person:{who.id}"))
        asked["metadata"]["only_permission"] = True
        answer = self.permissions.permissions_subject_permission(
            self.tenant, SubjectPermissionBody.from_dict(asked)
        )
        results = answer.results or {}
        return [a for a in DOC_ACTIONS if who.agent_can(a) and results.get(a) == ALLOWED]

    def docs(self, who: Who) -> list[str]:
        if not who.agent_can("view"):
            return []
        asked = self.question(
            entity_type="doc", permission="view", subject=subject(f"person:{who.id}"), page_size=100
        )
        answer = self.permissions.permissions_lookup_entity(
            self.tenant, LookupEntityBody.from_dict(asked)
        )
        return answer.entity_ids or []

    def people(self, doc: str) -> list[str]:
        asked = self.question(
            entity=entity(f"doc:{doc}"),
            permission="view",
            subject_reference={"type": "person", "relation": ""},
            page_size=100,
        )
        answer = self.permissions.permissions_lookup_subject(
            self.tenant, LookupSubjectBody.from_dict(asked)
        )
        return answer.subject_ids or []


authz = Permify()
