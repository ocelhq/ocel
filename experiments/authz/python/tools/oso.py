from pathlib import Path

from oso_cloud import Oso, Value, typed_var

import store
from authz import DOC_ACTIONS, Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Folder, Person, Role, RoleMember, Row, Share, TeamMember

POLICY = Path(__file__).parents[2] / "policies/oso/policy.polar"

# How many values each kind of fact has, to clear them all.
FACTS = {
    "has_role": 3,
    "has_relation": 3,
    "in_team": 2,
    "is_published": 1,
    "is_locked": 1,
    "shared": 3,
    "shared_until": 4,
    "role_allows": 3,
    "has_custom_role": 2,
}


def value(ref: str) -> Value:
    type_, _, id = ref.partition(":")
    return Value(type_.title(), id)


def facts(row: Row | None) -> list[tuple]:
    match row:
        case Person(id=id, company_id=company, role=role) if role != "guest":
            return [("has_role", Value("Person", id), role, Value("Company", company))]
        case TeamMember(team_id=team, person_id=person):
            return [("in_team", Value("Person", person), Value("Team", team))]
        case Folder(id=id, company_id=company, parent_id=parent, owner_id=owner):
            folder = Value("Folder", id)
            list_: list[tuple] = [
                ("has_relation", folder, "company", Value("Company", company)),
                ("has_role", Value("Person", owner), "owner", folder),
            ]
            if parent:
                list_.append(("has_relation", folder, "parent", Value("Folder", parent)))
            return list_
        case Doc(id=id, company_id=company, folder_id=folder, author_id=author):
            doc = Value("Doc", id)
            list_ = [
                ("has_relation", doc, "company", Value("Company", company)),
                ("has_relation", doc, "folder", Value("Folder", folder)),
                ("has_role", Value("Person", author), "author", doc),
            ]
            if row.status == "published":
                list_.append(("is_published", doc))
            if row.locked:
                list_.append(("is_locked", doc))
            return list_
        case Comment(id=id, doc_id=doc, author_id=author):
            return [
                ("has_relation", Value("Comment", id), "doc", Value("Doc", doc)),
                ("has_role", Value("Person", author), "author", Value("Comment", id)),
            ]
        case Share(thing=thing, who=who, role=role, expires_at=until):
            if not until:
                return [("shared", value(who), role, value(thing))]
            return [("shared_until", value(who), role, value(thing), int(until.timestamp()))]
        case Role(id=id, company_id=company, actions=actions):
            role, company = Value("CustomRole", id), Value("Company", company)
            return [("role_allows", role, action, company) for action in actions]
        case RoleMember(role_id=role, person_id=person):
            return [("has_custom_role", Value("Person", person), Value("CustomRole", role))]
    return []


class OsoCloud(Authz):
    # The address and key of Oso's own dev server. The real thing is a hosted service.
    oso = Oso("http://127.0.0.1:55456", "e_0123456789_12345_osotesttoken01xiIn")

    def start(self) -> None:
        self.oso.policy(POLICY.read_text())
        with self.oso.batch() as tx:
            for name, size in FACTS.items():
                tx.delete((name, *[None] * size))
            for row in store.everything():
                for fact in facts(row):
                    tx.insert(fact)

    def changed(self, before: Row | None, after: Row | None) -> None:
        with self.oso.batch() as tx:
            for fact in facts(before):
                tx.delete(fact)
            for fact in facts(after):
                tx.insert(fact)

    # What an agent may do isn't in Oso. `who.agent_can` is the app checking it.

    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        return who.agent_can(action) and self.oso.authorize(
            Value("Person", who.id), action, value(str(thing))
        )

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        actions = self.oso.actions(Value("Person", who.id), Value("Doc", doc))
        return [a for a in DOC_ACTIONS if who.agent_can(a) and a in actions]

    def docs(self, who: Who) -> list[str]:
        return (
            self.oso.list(Value("Person", who.id), "view", "Doc") if who.agent_can("view") else []
        )

    def people(self, doc: str) -> list[str]:
        person = typed_var("Person")
        return self.oso.build_query(("allow", person, "view", Value("Doc", doc))).evaluate(person)


authz = OsoCloud()
