import { readFile } from "node:fs/promises";
import { type SQL, sql } from "drizzle-orm";
import { type Authz, docActions, type Who } from "../authz.ts";
import * as store from "../store.ts";

/** The tables' owner skips every policy, so the app has to become someone else first. */
const as = <T extends Record<string, unknown>>(who: Who, query: SQL) =>
  store.db.transaction(async (tx) => {
    await tx.execute(sql`set local role docs_app`);
    await tx.execute(sql`
      select set_config('app.person', ${who.id}, true),
             set_config('app.only', ${who.only?.join(",") ?? ""}, true)
    `);
    return (await tx.execute<T>(query)).rows;
  });

export default {
  async start() {
    await store.pool.query(
      await readFile(new URL("../../policies/postgres/rls.sql", import.meta.url), "utf8"),
    );
  },
  /**
   * Row-level security only knows select, insert, update and delete, so "may they publish this?"
   * calls the function behind the policies instead.
   */
  async can(who, action, { type, id }) {
    const allowed =
      type === "company"
        ? sql`select role = 'admin' as can from people where id = ${who.id} and company_id = ${id}`
        : sql`
            select ${sql.raw(`${type}_can`)}(${who.id}, ${action}, thing) as can
            from ${sql.identifier(`${type}s`)} as thing where id = ${id}
          `;
    const { rows } = await store.db.execute<{ can: boolean }>(allowed);
    return !!rows[0]?.can && (!who.only || who.only.includes(action));
  },
  async allowed(who, id) {
    const { rows } = await store.db.execute<{ action: (typeof docActions)[number] }>(sql`
      select action from docs, unnest(${sql.param([...docActions])}::text[]) as action
      where id = ${id} and doc_can(${who.id}, action, docs)
    `);
    return rows.flatMap(({ action }) => (!who.only || who.only.includes(action) ? action : []));
  },
  /** This is what it's for: no where clause, and only their docs come back. */
  async docs(who) {
    const rows = await as<{ id: string }>(who, sql`select id from docs`);
    return rows.map((row) => row.id);
  },
  async people(id) {
    const { rows } = await store.db.execute<{ id: string }>(sql`
      select people.id from people, docs where docs.id = ${id} and doc_can(people.id, 'view', docs)
    `);
    return rows.map((row) => row.id);
  },
} satisfies Authz;
