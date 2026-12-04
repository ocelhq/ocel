import { readFile } from "node:fs/promises";
import { grpc } from "@permify/permify-node";
import { type Authz, docActions, type Who } from "../authz.ts";
import * as store from "../store.ts";

const permify = grpc.newClient({
  endpoint: "127.0.0.1:55453",
  insecure: true,
  cert: null,
  pk: null,
  certChain: null,
});
let tenantId: string;
/** Sending back the token of the last write is what makes a check see it. */
let snapToken = "";

/** [entity, relation, subject] as in doc:roadmap viewer team:design#member */
type Tuple = [entity: string, relation: string, subject: string];
type Attribute = [entity: string, name: string, value: boolean | number];
type Data = { tuples: Tuple[]; attributes?: Attribute[] };

function data(row: store.Row | undefined): Data {
  switch (row?.table) {
    case "person":
      return {
        tuples:
          row.role === "guest" ? [] : [[`company:${row.companyId}`, row.role, `person:${row.id}`]],
      };
    case "teamMember":
      return { tuples: [[`team:${row.teamId}`, "member", `person:${row.personId}`]] };
    case "folder": {
      const folder = `folder:${row.id}`;
      const tuples: Tuple[] = [
        [folder, "company", `company:${row.companyId}`],
        [folder, "owner", `person:${row.ownerId}`],
      ];
      if (row.parentId) tuples.push([folder, "parent", `folder:${row.parentId}`]);
      return { tuples };
    }
    case "doc": {
      const doc = `doc:${row.id}`;
      const tuples: Tuple[] = [
        [doc, "company", `company:${row.companyId}`],
        [doc, "folder", `folder:${row.folderId}`],
        [doc, "author", `person:${row.authorId}`],
      ];
      if (row.status === "published") tuples.push([doc, "published", `company:${row.companyId}`]);
      return { tuples, attributes: [[doc, "locked", row.locked]] };
    }
    case "comment":
      return {
        tuples: [
          [`comment:${row.id}`, "doc", `doc:${row.docId}`],
          [`comment:${row.id}`, "author", `person:${row.authorId}`],
        ],
      };
    case "share": {
      const who = row.who.startsWith("team:") ? `${row.who}#member` : row.who;
      if (!row.expiresAt) return { tuples: [[row.thing, row.role, who]] };
      const share = `share:${row.thing}-${row.who}`.replace(/(?<=:.*):/g, "_");
      return {
        tuples: [
          [row.thing, `${row.role}_until`, share],
          [share, "with", who],
        ],
        attributes: [[share, "until", row.expiresAt.getTime()]],
      };
    }
    case "role":
      return {
        tuples: row.actions.map((action) => [
          `company:${row.companyId}`,
          `can_${action}`,
          `role:${row.id}#member`,
        ]),
      };
    case "roleMember":
      return { tuples: [[`role:${row.roleId}`, "member", `person:${row.personId}`]] };
    default:
      return { tuples: [] };
  }
}

const entity = (ref: string) => {
  const [type = "", id = ""] = ref.split(":");
  return { type, id };
};
const subject = (ref: string) => {
  const [of = "", relation = ""] = ref.split("#");
  return { ...entity(of), relation };
};

/** Attribute values travel as protobuf `Any`, and the client leaves encoding them to you. */
function encode(value: boolean | number) {
  if (typeof value === "boolean") {
    return {
      typeUrl: "type.googleapis.com/base.v1.BooleanValue",
      value: Buffer.from([8, value ? 1 : 0]),
    };
  }
  const bytes = Buffer.alloc(9);
  bytes.writeUInt8(9);
  bytes.writeDoubleLE(value, 1);
  return { typeUrl: "type.googleapis.com/base.v1.DoubleValue", value: bytes };
}

async function write({ tuples, attributes = [] }: Data) {
  const written = await permify.data.write({
    tenantId,
    metadata: { schemaVersion: "" },
    tuples: tuples.map(([of, relation, who]) => ({
      entity: entity(of),
      relation,
      subject: subject(who),
    })),
    attributes: attributes.map(([of, attribute, value]) => ({
      entity: entity(of),
      attribute,
      value: encode(value),
    })),
  });
  snapToken = written.snapToken;
}

async function remove([of, relation, who]: Tuple) {
  const { type, id } = entity(of);
  const { id: subjectId, ...rest } = subject(who);
  const deleted = await permify.data.delete({
    tenantId,
    tupleFilter: {
      entity: { type, ids: [id] },
      relation,
      subject: { ...rest, ids: [subjectId] },
    },
    attributeFilter: { entity: { type: "", ids: [] }, attributes: [] },
  });
  snapToken = deleted.snapToken;
}

const question = (who: Who) => ({
  tenantId,
  subject: subject(`person:${who.id}`),
  context: { tuples: [], attributes: [], data: { now: Date.now() } },
});
const metadata = () => ({ schemaVersion: "", snapToken, depth: 50 });
const ALLOWED = 1;

/** What an agent may do isn't in Permify. The app checks it. */
const agentCan = (who: Who, action: string) => !who.only || who.only.includes(action);

export default {
  async start() {
    tenantId = `docs-${Date.now()}`;
    await permify.tenancy.create({ id: tenantId, name: "docs" });
    const schema = await readFile(
      new URL("../../policies/permify/schema.perm", import.meta.url),
      "utf8",
    );
    await permify.schema.write({ tenantId, schema });
    const all = (await store.everything()).map(data);
    await write({
      tuples: all.flatMap((row) => row.tuples),
      attributes: all.flatMap((row) => row.attributes ?? []),
    });
  },
  async changed(before, after) {
    const now = data(after);
    for (const tuple of data(before).tuples) {
      if (!now.tuples.some((other) => other.join() === tuple.join())) await remove(tuple);
    }
    if (now.tuples.length) await write(now);
  },
  async can(who, action, thing) {
    if (!agentCan(who, action)) return false;
    const { can } = await permify.permission.check({
      ...question(who),
      metadata: metadata(),
      entity: thing,
      permission: action,
      arguments: [],
    });
    return can === ALLOWED;
  },
  async allowed(who, id) {
    const { results } = await permify.permission.subjectPermission({
      ...question(who),
      metadata: { ...metadata(), onlyPermission: true },
      entity: { type: "doc", id },
    });
    return docActions.filter((action) => agentCan(who, action) && results[action] === ALLOWED);
  },
  async docs(who) {
    if (!agentCan(who, "view")) return [];
    const { entityIds } = await permify.permission.lookupEntity({
      ...question(who),
      metadata: metadata(),
      entityType: "doc",
      permission: "view",
      scope: {},
      pageSize: 100,
      continuousToken: "",
    });
    return entityIds;
  },
  async people(id) {
    const { subjectIds } = await permify.permission.lookupSubject({
      ...question({ id: "" }),
      metadata: metadata(),
      entity: { type: "doc", id },
      permission: "view",
      subjectReference: { type: "person", relation: "" },
      arguments: [],
      pageSize: 100,
      continuousToken: "",
    });
    return subjectIds;
  },
} satisfies Authz;
