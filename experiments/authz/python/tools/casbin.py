from datetime import UTC, datetime
from pathlib import Path

import casbin

import store
from authz import DOC_ACTIONS, Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Folder, Person, Role, RoleMember, Row, Share, TeamMember

MODEL = Path(__file__).parents[2] / "policies/casbin/model.conf"

Rule = tuple[str, ...]


def allow(who: str, thing: str, actions: list[str], why: str, until: str = "") -> list[Rule]:
    return [("p", who, thing, action, why, until, "allow") for action in actions]


def deny(who: str, thing: str, actions: list[str], why: str) -> list[Rule]:
    return [("p", who, thing, action, why, "", "deny") for action in actions]


def rules(row: Row | None) -> list[Rule]:
    """Every row of the app becomes rules, and they all live in this process's memory."""
    match row:
        case Person(id=id, company_id=company, role=role):
            return [
                ("g", f"person:{id}", f"{role}:{company}"),
                ("g", f"person:{id}", f"everyone:{company}"),
                *allow(
                    f"admin:{company}",
                    f"company:{company}",
                    [*DOC_ACTIONS, "add", "manage"],
                    "admin",
                ),
            ]
        case TeamMember(team_id=team, person_id=person):
            return [("g", f"person:{person}", f"team:{team}")]
        case Folder(id=id, company_id=company, parent_id=parent, owner_id=owner):
            actions = ["view", "edit", "share", "add"]
            return [
                ("g2", f"folder:{id}", f"folder:{parent}" if parent else f"company:{company}"),
                *allow(f"person:{owner}", f"folder:{id}", actions, "owner"),
            ]
        case Doc(id=id, company_id=company, folder_id=folder, author_id=author):
            doc, author = f"doc:{id}", f"person:{author}"
            list_ = [
                ("g2", doc, f"folder:{folder}"),
                *allow(author, doc, ["view", "edit", "delete", "share"], "author"),
                *deny(author, doc, ["publish"], "author"),
            ]
            if row.status == "published":
                list_ += allow(f"member:{company}", doc, ["view"], "published")
            if row.locked:
                list_ += deny(f"everyone:{company}", doc, ["edit", "delete"], "locked")
            return list_
        case Comment(id=id, doc_id=doc, author_id=author):
            return [
                ("g2", f"comment:{id}", f"doc:{doc}"),
                *allow(f"person:{author}", f"comment:{id}", ["edit"], "author"),
            ]
        case Share(thing=thing, who=who, role=role, expires_at=until):
            actions = ["view", "edit", "add"] if role == "editor" else ["view"]
            return allow(who, thing, actions, "share", until.isoformat() if until else "")
        case Role(id=id, company_id=company, actions=actions):
            return allow(f"role:{id}", f"company:{company}", actions, "role")
        case RoleMember(role_id=role, person_id=person):
            return [("g", f"person:{person}", f"role:{role}")]
    return []


def not_ended(until: str) -> bool:
    return not until or datetime.fromisoformat(until) > datetime.now(UTC)


class Casbin(Authz):
    enforcer: casbin.SyncedEnforcer

    def start(self) -> None:
        self.enforcer = casbin.SyncedEnforcer(str(MODEL))
        self.enforcer.add_function("notEnded", not_ended)
        for row in store.everything():
            self.changed(None, row)

    def changed(self, before: Row | None, after: Row | None) -> None:
        old, now = rules(before), rules(after)
        for kind, *rule in (rule for rule in old if rule not in now):
            if kind == "p":
                self.enforcer.remove_policy(*rule)
            else:
                self.enforcer.remove_named_grouping_policy(kind, *rule)
        for kind, *rule in (rule for rule in now if rule not in old):
            if kind == "p":
                self.enforcer.add_policy(*rule)
            else:
                self.enforcer.add_named_grouping_policy(kind, *rule)

    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        # Deleting a comment takes its author, or anyone who can edit the doc it's in.
        asked = "edit" if thing.type == "comment" else action
        return who.agent_can(action) and self.enforcer.enforce(
            f"person:{who.id}", str(thing), asked
        )

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        return [action for action in DOC_ACTIONS if self.can(who, action, Thing("doc", doc))]

    def docs(self, who: Who) -> list[str]:
        """There is no "what can they see?", so every doc in the company is checked."""
        me = store.get(Person, who.id)
        docs = store.in_company(Doc, me.company_id) if me else []
        return [doc.id for doc in docs if self.can(who, "view", Thing("doc", doc.id))]

    def people(self, doc: str) -> list[str]:
        row = store.get(Doc, doc)
        people = store.in_company(Person, row.company_id) if row else []
        return [p.id for p in people if self.can(Who(p.id), "view", Thing("doc", doc))]


authz = Casbin()
