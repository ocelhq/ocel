from dataclasses import dataclass
from pathlib import Path
from typing import Any

from cedarpy import PolicySet, Schema, is_authorized_batch, validate_policies

import store
from authz import DOC_ACTIONS, Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Folder, Person

POLICIES = Path(__file__).parents[2] / "policies/cedar"
TEXT = (POLICIES / "policies.cedar").read_text() + (POLICIES / "templates.cedar").read_text()
SCHEMA = (POLICIES / "schema.cedarschema").read_text()
schema, policies = Schema.from_str(SCHEMA), PolicySet.from_str(TEXT)


def uid(ref: str) -> dict[str, str]:
    type_, _, id = ref.partition(":")
    return {"type": type_.title(), "id": id}


def entity(ref: str, parents: list[str], **attrs: Any) -> dict[str, Any]:
    return {"uid": uid(ref), "attrs": attrs, "parents": [uid(parent) for parent in parents]}


@dataclass
class Asking:
    who: Who
    policies: PolicySet
    entities: list[dict[str, Any]]


def load(who: Who) -> Asking | None:
    """Cedar stores nothing. The app loads what the question might need."""
    me = store.get(Person, who.id)
    if not me:
        return None
    held = store.held(who.id)
    company, person = f"company:{me.company_id}", f"person:{me.id}"

    teams = [f"team:{team}" for team in held.teams]
    roles = [f"role:{role.id}" for role in held.roles]
    entities = [entity(person, teams + roles, company={"__entity": uid(company)}, role=me.role)]
    for folder in store.in_company(Folder, me.company_id):
        parent = f"folder:{folder.parent_id}" if folder.parent_id else company
        entities.append(entity(f"folder:{folder.id}", [parent]))

    links = []
    for folder in held.owns:
        links += [(name, person, f"folder:{folder.id}") for name in ("owner", "owner_comments")]
    for share in held.shares:
        links.append((share.role, share.who, share.thing))
        if share.role == "editor":
            links.append(("editor_comments", share.who, share.thing))
    for role in held.roles:
        links += [(f"can_{action}", f"role:{role.id}", company) for action in role.actions]
        if "edit" in role.actions:
            links.append(("can_edit_comments", f"role:{role.id}", company))
    linked = policies.with_linked_batch(
        [
            {
                "template_id": template,
                "new_id": f"{template}-{i}",
                "values": {"?principal": uid(principal), "?resource": uid(resource)},
            }
            for i, (template, principal, resource) in enumerate(links)
        ]
    )
    return Asking(who, linked, entities)


def doc_entity(doc: Doc) -> dict[str, Any]:
    return entity(
        f"doc:{doc.id}",
        [f"folder:{doc.folder_id}"],
        company={"__entity": uid(f"company:{doc.company_id}")},
        author={"__entity": uid(f"person:{doc.author_id}")},
        published=doc.status == "published",
        locked=doc.locked,
    )


def entities(thing: Thing) -> list[dict[str, Any]]:
    if thing.type == "comment":
        comment = store.get(Comment, thing.id)
        doc = comment and store.get(Doc, comment.doc_id)
        if not comment or not doc:
            return []
        of = f"doc:{doc.id}"
        author = {"__entity": uid(f"person:{comment.author_id}")}
        return [doc_entity(doc), entity(str(thing), [of], doc={"__entity": uid(of)}, author=author)]
    doc = store.get(Doc, thing.id) if thing.type == "doc" else None
    return [doc_entity(doc)] if doc else []


def ask(me: Asking, questions: list[tuple[Action, Thing]], loaded: list[dict]) -> list[bool]:
    answers = is_authorized_batch(
        [
            {
                "principal": uid(f"person:{me.who.id}"),
                "action": {"type": "Action", "id": action},
                "resource": uid(str(thing)),
                "context": {
                    "action": action,
                    **({"only": me.who.only} if me.who.only is not None else {}),
                },
            }
            for action, thing in questions
        ],
        me.policies,
        me.entities + loaded,
        schema,
    )
    return [answer.allowed for answer in answers]


class Cedar(Authz):
    def start(self) -> None:
        """A typo in a field or an action is caught here, before anyone asks anything."""
        checked = validate_policies(TEXT, SCHEMA)
        if not checked.validation_passed:
            raise ValueError(checked.errors[0])

    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        me = load(who)
        return me is not None and ask(me, [(action, thing)], entities(thing))[0]

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        me, thing = load(who), Thing("doc", doc)
        if not me:
            return []
        answers = ask(me, [(action, thing) for action in DOC_ACTIONS], entities(thing))
        return [action for action, yes in zip(DOC_ACTIONS, answers, strict=True) if yes]

    def docs(self, who: Who) -> list[str]:
        """There is no "what can they see?", so every doc in the company is loaded and checked."""
        me, person = load(who), store.get(Person, who.id)
        if not me or not person:
            return []
        docs = store.in_company(Doc, person.company_id)
        questions: list[tuple[Action, Thing]] = [("view", Thing("doc", doc.id)) for doc in docs]
        answers = ask(me, questions, [doc_entity(doc) for doc in docs])
        return [doc.id for doc, yes in zip(docs, answers, strict=True) if yes]

    def people(self, doc: str) -> list[str]:
        row = store.get(Doc, doc)
        people = store.in_company(Person, row.company_id) if row else []
        return [p.id for p in people if self.can(Who(p.id), "view", Thing("doc", doc))]


authz = Cedar()
