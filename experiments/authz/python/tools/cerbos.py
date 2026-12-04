from dataclasses import asdict
from typing import Any

from cerbos.effect.v1.effect_pb2 import EFFECT_ALLOW
from cerbos.engine.v1 import engine_pb2
from cerbos.request.v1.request_pb2 import CheckResourcesRequest
from cerbos.sdk.grpc.client import CerbosClient
from cerbos_sqlalchemy import get_query
from google.protobuf.json_format import ParseDict

import store
from authz import DOC_ACTIONS, Action, Authz, DocAction, Thing, Who
from store import Comment, Doc, Folder, Person

COLUMNS = {
    "request.resource.attr.id": Doc.id,
    "request.resource.attr.companyId": Doc.company_id,
    "request.resource.attr.folderId": Doc.folder_id,
    "request.resource.attr.authorId": Doc.author_id,
    "request.resource.attr.status": Doc.status,
    "request.resource.attr.locked": Doc.locked,
}


def principal(id: str) -> engine_pb2.Principal | None:
    """Cerbos knows nothing about the app. Every question carries the person and the thing."""
    me = store.facts(id)
    if not me:
        return None
    attr = store.camel(asdict(me))
    return ParseDict({"id": id, "roles": [me.role], "attr": attr}, engine_pb2.Principal())


def resource(thing: Thing) -> engine_pb2.Resource | None:
    attr: dict[str, Any] = {}
    match thing.type:
        case "folder":
            folder = store.get(Folder, thing.id)
            if not folder:
                return None
            attr = folder.fields()
        case "doc":
            doc = store.get(Doc, thing.id)
            if not doc:
                return None
            attr = doc.fields()
        case "comment":
            comment = store.get(Comment, thing.id)
            doc = comment and store.get(Doc, comment.doc_id)
            if not comment or not doc:
                return None
            attr = {**doc.fields(), "written_by": comment.author_id}
    sent = {"kind": thing.type, "id": thing.id, "attr": store.camel(attr)}
    return ParseDict(sent, engine_pb2.Resource())


class Cerbos(Authz):
    cerbos = CerbosClient("127.0.0.1:55454", tls_verify=False)

    # A rule can't see which action was asked for, so the app checks what an agent may do.

    def can(self, who: Who, action: Action, thing: Thing) -> bool:
        me, what = principal(who.id), resource(thing)
        if not me or not what or not who.agent_can(action):
            return False
        return self.cerbos.is_allowed(action, me, what)

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        me, what = principal(who.id), resource(Thing("doc", doc))
        if not me or not what:
            return []
        entry = CheckResourcesRequest.ResourceEntry(resource=what, actions=DOC_ACTIONS)
        actions = self.cerbos.check_resources(me, [entry]).results[0].actions
        return [a for a in DOC_ACTIONS if who.agent_can(a) and actions[a] == EFFECT_ALLOW]

    def docs(self, who: Who) -> list[str]:
        """Cerbos answers with the conditions that are left, and the adapter makes them a query."""
        me = principal(who.id)
        if not me or not who.agent_can("view"):
            return []
        kind = engine_pb2.PlanResourcesInput.Resource(kind="doc")
        plan = self.cerbos.plan_resources("view", me, kind)
        with store.session() as db:
            return [doc.id for doc in db.scalars(get_query(plan, Doc, COLUMNS))]

    def people(self, doc: str) -> list[str]:
        row = store.get(Doc, doc)
        people = store.in_company(Person, row.company_id) if row else []
        return [p.id for p in people if self.can(Who(p.id), "view", Thing("doc", doc))]


authz = Cerbos()
