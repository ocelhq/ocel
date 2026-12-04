import { OPAClient } from "@open-policy-agent/opa";
import { getTableColumns, sql } from "drizzle-orm";
import type { Authz, DocAction, Thing, Who } from "../authz.ts";
import * as store from "../store.ts";

const opa = new OPAClient("http://127.0.0.1:55455");

/** OPA writes SQL with the names from the policy, so it needs to know the columns behind them. */
const columns = Object.fromEntries(
  Object.entries(getTableColumns(store.docs)).map(([key, column]) => [key, column.name]),
);

/** OPA knows nothing about the app. Every question carries the person and the thing. */
async function input(who: Who, { type, id }: Thing) {
  const user = await store.facts(who.id);
  if (!user) return undefined;
  const asked = who.only ? { user, only: who.only } : { user };
  switch (type) {
    case "company":
      return { ...asked, company: { id } };
    case "folder":
      return { ...asked, folder: await store.folder(id) };
    case "doc":
      return { ...asked, docs: await store.doc(id) };
    case "comment": {
      const comment = await store.comment(id);
      return { ...asked, comment, docs: comment && (await store.doc(comment.docId)) };
    }
  }
}

async function can(who: Who, action: string, thing: Thing) {
  const asked = await input(who, thing);
  if (!asked) return false;
  const allowed = await opa.evaluate<typeof asked, string[]>(`app/${thing.type}`, asked);
  return allowed.includes(action);
}

export default {
  async start() {},
  can,
  async allowed(who, id) {
    const asked = await input(who, { type: "doc", id });
    return asked ? opa.evaluate<typeof asked, DocAction[]>("app/doc", asked) : [];
  },
  /** OPA turns the rule into a where clause, and the app runs it. */
  async docs(who) {
    const user = await store.facts(who.id);
    if (!user) return [];
    const { query } = await opa.getFilters(
      "app/list",
      who.only ? { user, only: who.only } : { user },
      {
        target: "postgresql",
        unknowns: ["input.docs"],
        tableMappings: { docs: columns },
      },
    );
    // No query means nothing is allowed, an empty one means everything is.
    if (query === undefined) return [];
    const rows = await store.db.execute<{ id: string }>(
      sql`select id from docs ${sql.raw(query as string)}`,
    );
    return rows.rows.map((row) => row.id);
  },
  async people(id) {
    const doc = await store.doc(id);
    const ids = doc ? await store.colleagues(doc.companyId) : [];
    const sees = await Promise.all(ids.map((who) => can({ id: who }, "view", { type: "doc", id })));
    return ids.filter((_, i) => sees[i]);
  },
} satisfies Authz;
