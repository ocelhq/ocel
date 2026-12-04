import { readFile } from "node:fs/promises";
import { v1 } from "@authzed/authzed-node";
import { type Authz, docActions, type Thing, type Who } from "../authz.ts";
import * as store from "../store.ts";

/** "127.0.0.1" crashes the process: the client only sends its token to an address starting "localhost:". */
const { promises: spicedb } = v1.NewClient(
  "local",
  "localhost:55451",
  v1.ClientSecurity.INSECURE_LOCALHOST_ALLOWED,
);

/** [resource, relation, subject, expires] as in doc:roadmap#viewer@team:design#member */
type Tuple = [resource: string, relation: string, subject: string, expires?: Date | null];

function tuples(row: store.Row | undefined): Tuple[] {
  switch (row?.table) {
    case "person":
      return row.role === "guest"
        ? []
        : [[`company:${row.companyId}`, row.role, `person:${row.id}`]];
    case "teamMember":
      return [[`team:${row.teamId}`, "member", `person:${row.personId}`]];
    case "folder":
      return [
        [`folder:${row.id}`, "company", `company:${row.companyId}`],
        [`folder:${row.id}`, "owner", `person:${row.ownerId}`],
        ...(row.parentId
          ? [[`folder:${row.id}`, "parent", `folder:${row.parentId}`] satisfies Tuple]
          : []),
      ];
    case "doc": {
      const doc = `doc:${row.id}`;
      const list: Tuple[] = [
        [doc, "company", `company:${row.companyId}`],
        [doc, "folder", `folder:${row.folderId}`],
        [doc, "author", `person:${row.authorId}`],
      ];
      if (row.status === "published") list.push([doc, "published", `company:${row.companyId}`]);
      if (row.locked) list.push([doc, "locked", "person:*"]);
      return list;
    }
    case "comment":
      return [
        [`comment:${row.id}`, "doc", `doc:${row.docId}`],
        [`comment:${row.id}`, "author", `person:${row.authorId}`],
      ];
    case "share": {
      const who = row.who.startsWith("team:") ? `${row.who}#member` : row.who;
      return [[row.thing, row.role, who, row.expiresAt]];
    }
    case "role":
      return row.actions.map((action) => [
        `company:${row.companyId}`,
        `can_${action}`,
        `role:${row.id}#member`,
      ]);
    case "roleMember":
      return [[`role:${row.roleId}`, "member", `person:${row.personId}`]];
    default:
      return [];
  }
}

const object = (ref: string) => {
  const [objectType = "", objectId = ""] = ref.split(":");
  return v1.ObjectReference.create({ objectType, objectId });
};
const subject = (ref: string) => {
  const [of = "", optionalRelation = ""] = ref.split("#");
  return v1.SubjectReference.create({ object: object(of), optionalRelation });
};

const timestamp = (date: Date) => ({
  seconds: String(Math.floor(date.getTime() / 1000)),
  nanos: (date.getTime() % 1000) * 1_000_000,
});

const { TOUCH, DELETE } = v1.RelationshipUpdate_Operation;
const update = (
  operation: v1.RelationshipUpdate_Operation,
  [resource, relation, who, expires]: Tuple,
) =>
  v1.RelationshipUpdate.create({
    operation,
    relationship: {
      resource: object(resource),
      relation,
      subject: subject(who),
      ...(expires ? { optionalExpiresAt: timestamp(expires) } : {}),
    },
  });

/** Without this SpiceDB may answer from a few seconds ago, so someone you just removed still gets in. */
const consistency = v1.Consistency.create({
  requirement: { oneofKind: "fullyConsistent", fullyConsistent: true },
});

/** What an agent may do isn't in SpiceDB. The app checks it. */
const agentCan = (who: Who, action: string) => !who.only || who.only.includes(action);

export default {
  async start() {
    const schema = await readFile(
      new URL("../../policies/spicedb/schema.zed", import.meta.url),
      "utf8",
    );
    await spicedb.writeSchema(v1.WriteSchemaRequest.create({ schema }));
    for (const resourceType of ["team", "role", "company", "folder", "doc", "comment"]) {
      await spicedb.deleteRelationships(
        v1.DeleteRelationshipsRequest.create({ relationshipFilter: { resourceType } }),
      );
    }
    const updates = (await store.everything()).flatMap(tuples).map((tuple) => update(TOUCH, tuple));
    await spicedb.writeRelationships(v1.WriteRelationshipsRequest.create({ updates }));
  },
  async changed(before, after) {
    const now = tuples(after);
    const gone = tuples(before).filter(
      ([a, b, c]) => !now.some(([x, y, z]) => a === x && b === y && c === z),
    );
    const updates = [...gone.map((t) => update(DELETE, t)), ...now.map((t) => update(TOUCH, t))];
    await spicedb.writeRelationships(v1.WriteRelationshipsRequest.create({ updates }));
  },
  async can(who: Who, action: string, thing: Thing) {
    if (!agentCan(who, action)) return false;
    const { permissionship } = await spicedb.checkPermission(
      v1.CheckPermissionRequest.create({
        resource: object(`${thing.type}:${thing.id}`),
        permission: action,
        subject: subject(`person:${who.id}`),
        consistency,
      }),
    );
    return permissionship === v1.CheckPermissionResponse_Permissionship.HAS_PERMISSION;
  },
  async allowed(who, id) {
    const { pairs } = await spicedb.checkBulkPermissions(
      v1.CheckBulkPermissionsRequest.create({
        consistency,
        items: docActions.map((permission) => ({
          resource: object(`doc:${id}`),
          permission,
          subject: subject(`person:${who.id}`),
        })),
      }),
    );
    return docActions.filter((action, i) => {
      const answer = pairs[i]?.response;
      return (
        agentCan(who, action) &&
        answer?.oneofKind === "item" &&
        answer.item.permissionship === v1.CheckPermissionResponse_Permissionship.HAS_PERMISSION
      );
    });
  },
  async docs(who) {
    if (!agentCan(who, "view")) return [];
    const found = await spicedb.lookupResources(
      v1.LookupResourcesRequest.create({
        resourceObjectType: "doc",
        permission: "view",
        subject: subject(`person:${who.id}`),
        consistency,
      }),
    );
    return found.map((doc) => doc.resourceObjectId);
  },
  async people(id) {
    const found = await spicedb.lookupSubjects(
      v1.LookupSubjectsRequest.create({
        resource: object(`doc:${id}`),
        permission: "view",
        subjectObjectType: "person",
        consistency,
      }),
    );
    return found.flatMap((person) => person.subject?.subjectObjectId ?? []);
  },
} satisfies Authz;
