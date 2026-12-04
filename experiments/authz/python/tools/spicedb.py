from datetime import datetime
from pathlib import Path

from authzed.api.v1 import (
    CheckBulkPermissionsRequest,
    CheckBulkPermissionsRequestItem,
    CheckPermissionRequest,
    CheckPermissionResponse,
    Consistency,
    DeleteRelationshipsRequest,
    InsecureClient,
    LookupResourcesRequest,
    LookupSubjectsRequest,
    ObjectReference,
    Relationship,
    RelationshipFilter,
    RelationshipUpdate,
    SubjectReference,
    WriteRelationshipsRequest,
    WriteSchemaRequest,
)

import store
from authz import DOC_ACTIONS, Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Folder, Person, Role, RoleMember, Row, Share, TeamMember

SCHEMA = Path(__file__).parents[2] / "policies/spicedb/schema.zed"
HAS_PERMISSION = CheckPermissionResponse.PERMISSIONSHIP_HAS_PERMISSION

# Without this SpiceDB may answer from a few seconds ago, so someone you just removed gets in.
NOW = Consistency(fully_consistent=True)

# (resource, relation, subject, expires) as in doc:roadmap#viewer@team:design#member
Tuple = tuple[str, str, str, datetime | None]


def tuples(row: Row | None) -> list[Tuple]:
    match row:
        case Person(id=id, company_id=company, role=role) if role != "guest":
            return [(f"company:{company}", role, f"person:{id}", None)]
        case TeamMember(team_id=team, person_id=person):
            return [(f"team:{team}", "member", f"person:{person}", None)]
        case Folder(id=id, company_id=company, parent_id=parent, owner_id=owner):
            list_: list[Tuple] = [
                (f"folder:{id}", "company", f"company:{company}", None),
                (f"folder:{id}", "owner", f"person:{owner}", None),
            ]
            if parent:
                list_.append((f"folder:{id}", "parent", f"folder:{parent}", None))
            return list_
        case Doc(id=id, company_id=company, folder_id=folder, author_id=author):
            list_ = [
                (f"doc:{id}", "company", f"company:{company}", None),
                (f"doc:{id}", "folder", f"folder:{folder}", None),
                (f"doc:{id}", "author", f"person:{author}", None),
            ]
            if row.status == "published":
                list_.append((f"doc:{id}", "published", f"company:{company}", None))
            if row.locked:
                list_.append((f"doc:{id}", "locked", "person:*", None))
            return list_
        case Comment(id=id, doc_id=doc, author_id=author):
            return [
                (f"comment:{id}", "doc", f"doc:{doc}", None),
                (f"comment:{id}", "author", f"person:{author}", None),
            ]
        case Share(thing=thing, who=who, role=role, expires_at=until):
            return [(thing, role, f"{who}#member" if who.startswith("team:") else who, until)]
        case Role(id=id, company_id=company, actions=actions):
            return [(f"company:{company}", f"can_{a}", f"role:{id}#member", None) for a in actions]
        case RoleMember(role_id=role, person_id=person):
            return [(f"role:{role}", "member", f"person:{person}", None)]
    return []


def object_(ref: str) -> ObjectReference:
    type_, _, id = ref.partition(":")
    return ObjectReference(object_type=type_, object_id=id)


def subject(ref: str) -> SubjectReference:
    of, _, relation = ref.partition("#")
    return SubjectReference(object=object_(of), optional_relation=relation)


def update(operation: RelationshipUpdate.Operation, tuple_: Tuple) -> RelationshipUpdate:
    resource, relation, who, until = tuple_
    relationship = Relationship(resource=object_(resource), relation=relation, subject=subject(who))
    if until:
        relationship.optional_expires_at.FromDatetime(until)
    return RelationshipUpdate(operation=operation, relationship=relationship)


class SpiceDB(Authz):
    client = InsecureClient("127.0.0.1:55451", "local")

    def write(self, updates: list[RelationshipUpdate]) -> None:
        self.client.WriteRelationships(WriteRelationshipsRequest(updates=updates))

    def start(self) -> None:
        self.client.WriteSchema(WriteSchemaRequest(schema=SCHEMA.read_text()))
        for type_ in ("team", "role", "company", "folder", "doc", "comment"):
            everything = RelationshipFilter(resource_type=type_)
            self.client.DeleteRelationships(
                DeleteRelationshipsRequest(relationship_filter=everything)
            )
        touch = RelationshipUpdate.OPERATION_TOUCH
        self.write([update(touch, t) for row in store.everything() for t in tuples(row)])

    def changed(self, before: Row | None, after: Row | None) -> None:
        now = tuples(after)
        gone = [t for t in tuples(before) if t[:3] not in [other[:3] for other in now]]
        self.write(
            [update(RelationshipUpdate.OPERATION_DELETE, t) for t in gone]
            + [update(RelationshipUpdate.OPERATION_TOUCH, t) for t in now]
        )

    # What an agent may do isn't in SpiceDB. `who.agent_can` is the app checking it.

    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        if not who.agent_can(action):
            return False
        answer = self.client.CheckPermission(
            CheckPermissionRequest(
                resource=object_(str(thing)),
                permission=action,
                subject=subject(f"person:{who.id}"),
                consistency=NOW,
            )
        )
        return answer.permissionship == HAS_PERMISSION

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        answer = self.client.CheckBulkPermissions(
            CheckBulkPermissionsRequest(
                consistency=NOW,
                items=[
                    CheckBulkPermissionsRequestItem(
                        resource=object_(f"doc:{doc}"),
                        permission=action,
                        subject=subject(f"person:{who.id}"),
                    )
                    for action in DOC_ACTIONS
                ],
            )
        )
        return [
            action
            for action, pair in zip(DOC_ACTIONS, answer.pairs, strict=True)
            if who.agent_can(action) and pair.item.permissionship == HAS_PERMISSION
        ]

    def docs(self, who: Who) -> list[str]:
        if not who.agent_can("view"):
            return []
        found = self.client.LookupResources(
            LookupResourcesRequest(
                resource_object_type="doc",
                permission="view",
                subject=subject(f"person:{who.id}"),
                consistency=NOW,
            )
        )
        return [doc.resource_object_id for doc in found]

    def people(self, doc: str) -> list[str]:
        found = self.client.LookupSubjects(
            LookupSubjectsRequest(
                resource=object_(f"doc:{doc}"),
                permission="view",
                subject_object_type="person",
                consistency=NOW,
            )
        )
        return [person.subject.subject_object_id for person in found]


authz = SpiceDB()
