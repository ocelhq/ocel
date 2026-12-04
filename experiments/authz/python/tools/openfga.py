import json
from datetime import UTC, datetime
from pathlib import Path

from openfga_sdk import (
    CreateStoreRequest,
    FgaObject,
    RelationshipCondition,
    UserTypeFilter,
)
from openfga_sdk.client import ClientConfiguration
from openfga_sdk.client.models import (
    ClientCheckRequest,
    ClientListObjectsRequest,
    ClientListRelationsRequest,
    ClientTuple,
    ClientWriteRequest,
)
from openfga_sdk.client.models.list_users_request import ClientListUsersRequest
from openfga_sdk.sync import OpenFgaClient

import store
from authz import DOC_ACTIONS, Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Folder, Person, Role, RoleMember, Row, Share, TeamMember

# Python can't read model.fga, only the JSON made from it.
MODEL = Path(__file__).parents[2] / "policies/openfga/model.json"
API = "http://127.0.0.1:55452"

# Without this OpenFGA may answer from its cache.
FRESH = {"consistency": "HIGHER_CONSISTENCY"}


def tuples(row: Row | None) -> list[ClientTuple]:
    match row:
        case Person(id=id, company_id=company, role=role) if role != "guest":
            return [ClientTuple(f"person:{id}", role, f"company:{company}")]
        case TeamMember(team_id=team, person_id=person):
            return [ClientTuple(f"person:{person}", "member", f"team:{team}")]
        case Folder(id=id, company_id=company, parent_id=parent, owner_id=owner):
            list_ = [
                ClientTuple(f"company:{company}", "company", f"folder:{id}"),
                ClientTuple(f"person:{owner}", "owner", f"folder:{id}"),
            ]
            if parent:
                list_.append(ClientTuple(f"folder:{parent}", "parent", f"folder:{id}"))
            return list_
        case Doc(id=id, company_id=company, folder_id=folder, author_id=author):
            list_ = [
                ClientTuple(f"company:{company}", "company", f"doc:{id}"),
                ClientTuple(f"folder:{folder}", "folder", f"doc:{id}"),
                ClientTuple(f"person:{author}", "author", f"doc:{id}"),
            ]
            if row.status == "published":
                list_.append(ClientTuple(f"company:{company}", "published", f"doc:{id}"))
            if row.locked:
                list_.append(ClientTuple("person:*", "locked", f"doc:{id}"))
            return list_
        case Comment(id=id, doc_id=doc, author_id=author):
            return [
                ClientTuple(f"doc:{doc}", "doc", f"comment:{id}"),
                ClientTuple(f"person:{author}", "author", f"comment:{id}"),
            ]
        case Share(thing=thing, who=who, role=role, expires_at=until):
            condition = until and RelationshipCondition(
                name="not_ended", context={"until": until.isoformat()}
            )
            who = f"{who}#member" if who.startswith("team:") else who
            return [ClientTuple(who, role, thing, condition)]
        case Role(id=id, company_id=company, actions=actions):
            return [
                ClientTuple(f"role:{id}#member", f"can_{a}", f"company:{company}") for a in actions
            ]
        case RoleMember(role_id=role, person_id=person):
            return [ClientTuple(f"person:{person}", "member", f"role:{role}")]
    return []


def now() -> dict[str, int | str]:
    """Every question has to carry the time, for shares that end."""
    return {"now": datetime.now(UTC).isoformat()}


class OpenFGA(Authz):
    client: OpenFgaClient

    def start(self) -> None:
        with OpenFgaClient(ClientConfiguration(api_url=API)) as setup:
            made = setup.create_store(CreateStoreRequest(name="docs"))
        self.client = OpenFgaClient(ClientConfiguration(api_url=API, store_id=made.id))
        self.client.write_authorization_model(json.loads(MODEL.read_text()))
        self.client.write_tuples([t for row in store.everything() for t in tuples(row)])

    def changed(self, before: Row | None, after: Row | None) -> None:
        old, new = tuples(before), tuples(after)
        deletes = [ClientTuple(t.user, t.relation, t.object) for t in old if t not in new]
        writes = [t for t in new if t not in old]
        # One request can't delete a tuple and write it again with a new end date, so this is two.
        if deletes:
            self.client.write(ClientWriteRequest(deletes=deletes))
        if writes:
            self.client.write(ClientWriteRequest(writes=writes))

    # What an agent may do isn't in OpenFGA. `who.agent_can` is the app checking it.

    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        if not who.agent_can(action):
            return False
        asked = ClientCheckRequest(f"person:{who.id}", action, str(thing), context=now())
        return self.client.check(asked, FRESH).allowed

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        asked = ClientListRelationsRequest(
            f"person:{who.id}", [*DOC_ACTIONS], f"doc:{doc}", context=now()
        )
        relations = self.client.list_relations(asked, FRESH)
        return [a for a in DOC_ACTIONS if who.agent_can(a) and a in relations]

    def docs(self, who: Who) -> list[str]:
        if not who.agent_can("view"):
            return []
        asked = ClientListObjectsRequest(f"person:{who.id}", "view", "doc", context=now())
        objects = self.client.list_objects(asked, FRESH).objects
        return [object_.removeprefix("doc:") for object_ in objects]

    def people(self, doc: str) -> list[str]:
        asked = ClientListUsersRequest(
            object=FgaObject(type="doc", id=doc),
            relation="view",
            user_filters=[UserTypeFilter(type="person")],
            context=now(),
        )
        return [user.object.id for user in self.client.list_users(asked, FRESH).users]


authz = OpenFGA()
