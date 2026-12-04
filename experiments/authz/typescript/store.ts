import { readFile } from "node:fs/promises";
import { and, eq, gt, inArray, isNull, or, sql } from "drizzle-orm";
import { drizzle } from "drizzle-orm/node-postgres";
import { boolean, pgTable, primaryKey, text, timestamp } from "drizzle-orm/pg-core";
import pg from "pg";

export const people = pgTable("people", {
  id: text("id").primaryKey(),
  companyId: text("company_id").notNull(),
  role: text("role", { enum: ["admin", "member", "guest"] }).notNull(),
});
export const teams = pgTable("teams", {
  id: text("id").primaryKey(),
  companyId: text("company_id").notNull(),
});
export const teamMembers = pgTable(
  "team_members",
  { teamId: text("team_id").notNull(), personId: text("person_id").notNull() },
  (table) => [primaryKey({ columns: [table.teamId, table.personId] })],
);
export const folders = pgTable("folders", {
  id: text("id").primaryKey(),
  companyId: text("company_id").notNull(),
  parentId: text("parent_id"),
  ownerId: text("owner_id").notNull(),
});
export const docs = pgTable("docs", {
  id: text("id").primaryKey(),
  companyId: text("company_id").notNull(),
  folderId: text("folder_id").notNull(),
  authorId: text("author_id").notNull(),
  title: text("title").notNull(),
  status: text("status", { enum: ["draft", "published"] })
    .notNull()
    .default("draft"),
  locked: boolean("locked").notNull().default(false),
});
export const comments = pgTable("comments", {
  id: text("id").primaryKey(),
  docId: text("doc_id").notNull(),
  authorId: text("author_id").notNull(),
  body: text("body").notNull(),
});
export const shares = pgTable(
  "shares",
  {
    thing: text("thing").notNull(),
    who: text("who").notNull(),
    role: text("role", { enum: ["viewer", "editor"] }).notNull(),
    expiresAt: timestamp("expires_at", { withTimezone: true }),
  },
  (table) => [primaryKey({ columns: [table.thing, table.who] })],
);
export const roles = pgTable("roles", {
  id: text("id").primaryKey(),
  companyId: text("company_id").notNull(),
  actions: text("actions").array().notNull(),
});
export const roleMembers = pgTable(
  "role_members",
  { roleId: text("role_id").notNull(), personId: text("person_id").notNull() },
  (table) => [primaryKey({ columns: [table.roleId, table.personId] })],
);

export type Person = typeof people.$inferSelect;
export type Folder = typeof folders.$inferSelect;
export type Doc = typeof docs.$inferSelect;
export type Comment = typeof comments.$inferSelect;
export type Share = typeof shares.$inferSelect;

export type Row =
  | ({ table: "person" } & Person)
  | ({ table: "team" } & typeof teams.$inferSelect)
  | ({ table: "teamMember" } & typeof teamMembers.$inferSelect)
  | ({ table: "folder" } & Folder)
  | ({ table: "doc" } & Doc)
  | ({ table: "comment" } & Comment)
  | ({ table: "share" } & Share)
  | ({ table: "role" } & typeof roles.$inferSelect)
  | ({ table: "roleMember" } & { companyId: string } & typeof roleMembers.$inferSelect);

const server = process.env.POSTGRES ?? "postgres://postgres:postgres@127.0.0.1:55450";
const name = `authz_typescript_${process.env.TOOL?.replaceAll("-", "_")}`;

const admin = new pg.Client(`${server}/postgres`);
await admin.connect();
const { rowCount } = await admin.query("select 1 from pg_database where datname = $1", [name]);
if (!rowCount) await admin.query(`create database ${name}`);
await admin.end();

export const pool = new pg.Pool({ connectionString: `${server}/${name}` });
export const db = drizzle(pool);

export async function reset() {
  for (const file of ["schema", "seed"]) {
    await pool.query(await readFile(new URL(`../app/${file}.sql`, import.meta.url), "utf8"));
  }
}

const one = async <T>(rows: Promise<T[]>) => (await rows)[0];
export const person = (id: string) => one(db.select().from(people).where(eq(people.id, id)));
export const team = (id: string) => one(db.select().from(teams).where(eq(teams.id, id)));
export const folder = (id: string) => one(db.select().from(folders).where(eq(folders.id, id)));
export const doc = (id: string) => one(db.select().from(docs).where(eq(docs.id, id)));
export const comment = (id: string) => one(db.select().from(comments).where(eq(comments.id, id)));
export const role = (id: string) => one(db.select().from(roles).where(eq(roles.id, id)));
export const share = (thing: string, who: string) =>
  one(
    db
      .select()
      .from(shares)
      .where(and(eq(shares.thing, thing), eq(shares.who, who))),
  );

/** Every row, for tools that keep their own copy. */
export async function everything(): Promise<Row[]> {
  const tag = <T extends Row["table"], R>(table: T, rows: R[]) =>
    rows.map((row) => ({ table, ...row }));
  return [
    ...tag("person", await db.select().from(people)),
    ...tag("team", await db.select().from(teams)),
    ...tag("teamMember", await db.select().from(teamMembers)),
    ...tag("folder", await db.select().from(folders)),
    ...tag("doc", await db.select().from(docs)),
    ...tag("comment", await db.select().from(comments)),
    ...tag("share", await db.select().from(shares)),
    ...tag("role", await db.select().from(roles)),
    ...tag(
      "roleMember",
      await db
        .select({
          roleId: roleMembers.roleId,
          personId: roleMembers.personId,
          companyId: roles.companyId,
        })
        .from(roleMembers)
        .innerJoin(roles, eq(roles.id, roleMembers.roleId)),
    ),
  ];
}

export type Facts = Person & {
  /** Doc actions from roles the company made. */
  actions: string[];
  /** Folders, with every folder inside them. */
  owns: string[];
  editsFolders: string[];
  viewsFolders: string[];
  editsDocs: string[];
  viewsDocs: string[];
};

/** What someone holds, for tools that don't store it. Teams, nesting and end dates are worked out here. */
export async function facts(id: string): Promise<Facts | undefined> {
  const me = await person(id);
  if (!me) return undefined;
  const { rows } = await db.execute<{ kind: string; role: string; ids: string[] }>(sql`
    with recursive held as (
      select thing, role from shares
      where (who = ${`person:${id}`}
          or who in (select 'team:' || team_id from team_members where person_id = ${id}))
        and (expires_at is null or expires_at > now())
    ), tree as (
      select id, 'owner' as role from folders where owner_id = ${id}
      union
      select substr(thing, 8), role from held where thing like 'folder:%'
      union
      select folders.id, tree.role from folders join tree on folders.parent_id = tree.id
    )
    select 'folder' as kind, role, array_agg(id) as ids from tree group by role
    union all
    select 'doc', role, array_agg(substr(thing, 5)) from held where thing like 'doc:%' group by role
    union all
    select 'actions', '', array_agg(distinct action)
    from role_members join roles on roles.id = role_id, unnest(actions) as action
    where person_id = ${id}
  `);
  const ids = (kind: string, role = "") =>
    rows.find((row) => row.kind === kind && row.role === role)?.ids ?? [];
  return {
    ...me,
    actions: ids("actions"),
    owns: ids("folder", "owner"),
    editsFolders: ids("folder", "editor"),
    viewsFolders: ids("folder", "viewer"),
    editsDocs: ids("doc", "editor"),
    viewsDocs: ids("doc", "viewer"),
  };
}

/** Everyone in a company, for tools that can't work out who can see a doc. */
export const colleagues = async (companyId: string) =>
  (await db.select().from(people).where(eq(people.companyId, companyId))).map((row) => row.id);

export const docsIn = (companyId: string) =>
  db.select().from(docs).where(eq(docs.companyId, companyId));

/** What someone was given, as the rows say it. Nesting is left to the tool, end dates are not. */
export async function held(id: string) {
  const inTeams = await db.select().from(teamMembers).where(eq(teamMembers.personId, id));
  const who = [`person:${id}`, ...inTeams.map((row) => `team:${row.teamId}`)];
  return {
    teams: inTeams.map((row) => row.teamId),
    shares: await db
      .select()
      .from(shares)
      .where(
        and(
          inArray(shares.who, who),
          or(isNull(shares.expiresAt), gt(shares.expiresAt, sql`now()`)),
        ),
      ),
    owns: await db.select().from(folders).where(eq(folders.ownerId, id)),
    roles: await db
      .select({ id: roles.id, companyId: roles.companyId, actions: roles.actions })
      .from(roles)
      .innerJoin(roleMembers, eq(roleMembers.roleId, roles.id))
      .where(eq(roleMembers.personId, id)),
  };
}

export const foldersIn = (companyId: string) =>
  db.select().from(folders).where(eq(folders.companyId, companyId));
