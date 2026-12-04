import { readFile } from "node:fs/promises";
import { ConsistencyPreference, OpenFgaClient, type TupleKey } from "@openfga/sdk";
import { transformer } from "@openfga/syntax-transformer";
import { type Authz, docActions, type Who } from "../authz.ts";
import * as store from "../store.ts";

const apiUrl = "http://127.0.0.1:55452";
let fga: OpenFgaClient;

const tuple = (user: string, relation: string, object: string): TupleKey => ({
  user,
  relation,
  object,
});

function tuples(row: store.Row | undefined): TupleKey[] {
  switch (row?.table) {
    case "person":
      return row.role === "guest"
        ? []
        : [tuple(`person:${row.id}`, row.role, `company:${row.companyId}`)];
    case "teamMember":
      return [tuple(`person:${row.personId}`, "member", `team:${row.teamId}`)];
    case "folder": {
      const folder = `folder:${row.id}`;
      return [
        tuple(`company:${row.companyId}`, "company", folder),
        tuple(`person:${row.ownerId}`, "owner", folder),
        ...(row.parentId ? [tuple(`folder:${row.parentId}`, "parent", folder)] : []),
      ];
    }
    case "doc": {
      const doc = `doc:${row.id}`;
      const company = `company:${row.companyId}`;
      return [
        tuple(company, "company", doc),
        tuple(`folder:${row.folderId}`, "folder", doc),
        tuple(`person:${row.authorId}`, "author", doc),
        ...(row.status === "published" ? [tuple(company, "published", doc)] : []),
        ...(row.locked ? [tuple("person:*", "locked", doc)] : []),
      ];
    }
    case "comment":
      return [
        tuple(`doc:${row.docId}`, "doc", `comment:${row.id}`),
        tuple(`person:${row.authorId}`, "author", `comment:${row.id}`),
      ];
    case "share": {
      const share = tuple(
        row.who.startsWith("team:") ? `${row.who}#member` : row.who,
        row.role,
        row.thing,
      );
      if (!row.expiresAt) return [share];
      const context = { until: row.expiresAt.toISOString() };
      return [{ ...share, condition: { name: "not_ended", context } }];
    }
    case "role":
      return row.actions.map((action) =>
        tuple(`role:${row.id}#member`, `can_${action}`, `company:${row.companyId}`),
      );
    case "roleMember":
      return [tuple(`person:${row.personId}`, "member", `role:${row.roleId}`)];
    default:
      return [];
  }
}

const same = (a: TupleKey) => (b: TupleKey) => JSON.stringify(a) === JSON.stringify(b);

/** Every question has to carry the time, for shares that end. */
const now = () => ({ now: new Date().toISOString() });

/** Without this OpenFGA may answer from its cache. */
const fresh = { consistency: ConsistencyPreference.HigherConsistency };

/** What an agent may do isn't in OpenFGA. The app checks it. */
const agentCan = (who: Who, action: string) => !who.only || who.only.includes(action);

export default {
  async start() {
    const model = await readFile(
      new URL("../../policies/openfga/model.fga", import.meta.url),
      "utf8",
    );
    const { id: storeId } = await new OpenFgaClient({ apiUrl }).createStore({ name: "docs" });
    fga = new OpenFgaClient({ apiUrl, storeId });
    await fga.writeAuthorizationModel(transformer.transformDSLToJSONObject(model));
    await fga.writeTuples((await store.everything()).flatMap(tuples));
  },
  async changed(before, after) {
    const [old, now] = [tuples(before), tuples(after)];
    const deletes = old
      .filter((tuple) => !now.some(same(tuple)))
      .map(({ user, relation, object }) => ({ user, relation, object }));
    const writes = now.filter((tuple) => !old.some(same(tuple)));
    // One request can't delete a tuple and write it again with a new end date, so this is two.
    if (deletes.length) await fga.write({ deletes });
    if (writes.length) await fga.write({ writes });
  },
  async can(who, action, thing) {
    if (!agentCan(who, action)) return false;
    const { allowed } = await fga.check(
      {
        user: `person:${who.id}`,
        relation: action,
        object: `${thing.type}:${thing.id}`,
        context: now(),
      },
      fresh,
    );
    return allowed ?? false;
  },
  async allowed(who, id) {
    const { relations } = await fga.listRelations(
      {
        user: `person:${who.id}`,
        object: `doc:${id}`,
        relations: [...docActions],
        context: now(),
      },
      fresh,
    );
    return docActions.filter((action) => agentCan(who, action) && relations.includes(action));
  },
  async docs(who) {
    if (!agentCan(who, "view")) return [];
    const { objects } = await fga.listObjects(
      { user: `person:${who.id}`, relation: "view", type: "doc", context: now() },
      fresh,
    );
    return objects.map((object) => object.slice("doc:".length));
  },
  async people(id) {
    const { users } = await fga.listUsers(
      {
        object: { type: "doc", id },
        relation: "view",
        user_filters: [{ type: "person" }],
        context: now(),
      },
      fresh,
    );
    return users.flatMap((user) => user.object?.id ?? []);
  },
} satisfies Authz;
