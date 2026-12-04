import { and, asc, eq, inArray } from "drizzle-orm";
import express, { type Request } from "express";
import { type Action, type Authz, docActions, type Thing, type Who } from "./authz.ts";
import * as store from "./store.ts";

const { default: authz }: { default: Authz } = await import(`./tools/${process.env.TOOL}.ts`);

class Refused extends Error {
  status: number;
  constructor(status: number) {
    super(status === 404 ? "Not found" : "Not allowed");
    this.status = status;
  }
}

/** Signing in isn't what this is about: the caller says who they are. */
const caller = (request: Request): Who => {
  const only = request.header("x-only");
  return { id: request.header("x-user") ?? "", ...(only ? { only: only.split(",") } : {}) };
};

/** 404 when they can't see it at all, 403 when they can but can't do this. */
async function must(who: Who, action: Action, thing: Thing, seen: Thing = thing) {
  if (await authz.can(who, action, thing)) return;
  throw new Refused((await authz.can(who, "view", seen)) ? 403 : 404);
}

async function mustManage(who: Who, companyId: string) {
  if (await authz.can(who, "manage", { type: "company", id: companyId })) return;
  const person = await store.person(who.id);
  throw new Refused(person?.companyId === companyId ? 403 : 404);
}

const found = <T>(row: T | undefined): T => {
  if (!row) throw new Refused(404);
  return row;
};

const app = express();
app.use(express.json());

app.post("/reset", async (_request, response) => {
  await store.reset();
  await authz.start();
  response.json({});
});

app.get("/docs", async (request, response) => {
  const ids = await authz.docs(caller(request));
  const rows = await store.db
    .select({ id: store.docs.id, title: store.docs.title })
    .from(store.docs)
    .where(inArray(store.docs.id, ids))
    .orderBy(asc(store.docs.id));
  response.json(rows);
});

app.post("/docs", async (request, response) => {
  const who = caller(request);
  const { id, title } = request.body;
  const folder = found(await store.folder(request.body.folder));
  await must(who, "add", { type: "folder", id: folder.id });
  const [doc] = await store.db
    .insert(store.docs)
    .values({ id, title, folderId: folder.id, companyId: folder.companyId, authorId: who.id })
    .returning();
  await authz.changed?.(undefined, { table: "doc", ...found(doc) });
  response.json(doc);
});

app.get("/docs/:id", async (request, response) => {
  const who = caller(request);
  const doc = found(await store.doc(request.params.id));
  await must(who, "view", { type: "doc", id: doc.id });
  const can = await authz.allowed(who, doc.id);
  response.json({ ...doc, can: docActions.filter((action) => can.includes(action)) });
});

async function update(
  request: Request<{ id: string }>,
  action: Action,
  values: Partial<store.Doc>,
) {
  const before = found(await store.doc(request.params.id));
  await must(caller(request), action, { type: "doc", id: before.id });
  const [after] = await store.db
    .update(store.docs)
    .set(values)
    .where(eq(store.docs.id, before.id))
    .returning();
  await authz.changed?.({ table: "doc", ...before }, { table: "doc", ...found(after) });
  return after;
}

app.patch("/docs/:id", async (request, response) => {
  response.json(await update(request, "edit", { title: request.body.title }));
});

app.post("/docs/:id/publish", async (request, response) => {
  response.json(await update(request, "publish", { status: "published" }));
});

app.post("/docs/:id/lock", async (request, response) => {
  response.json(await update(request, "lock", { locked: request.body.locked }));
});

app.delete("/docs/:id", async (request, response) => {
  const doc = found(await store.doc(request.params.id));
  await must(caller(request), "delete", { type: "doc", id: doc.id });
  const thing = `doc:${doc.id}`;
  const comments = await store.db
    .delete(store.comments)
    .where(eq(store.comments.docId, doc.id))
    .returning();
  const shares = await store.db
    .delete(store.shares)
    .where(eq(store.shares.thing, thing))
    .returning();
  await store.db.delete(store.docs).where(eq(store.docs.id, doc.id));
  for (const comment of comments)
    await authz.changed?.({ table: "comment", ...comment }, undefined);
  for (const share of shares) await authz.changed?.({ table: "share", ...share }, undefined);
  await authz.changed?.({ table: "doc", ...doc }, undefined);
  response.json({});
});

app.get("/docs/:id/people", async (request, response) => {
  const doc = found(await store.doc(request.params.id));
  await must(caller(request), "share", { type: "doc", id: doc.id });
  response.json((await authz.people(doc.id)).sort());
});

for (const type of ["doc", "folder"] as const) {
  app.post(`/${type}s/:id/shares`, async (request, response) => {
    const thing = found(await store[type](request.params.id));
    await must(caller(request), "share", { type, id: thing.id });
    const { who, role, until } = request.body;
    const [kind, id] = who.split(":");
    const other = found(await (kind === "team" ? store.team(id) : store.person(id)));
    if (other.companyId !== thing.companyId) throw new Refused(404);
    const before = await store.share(`${type}:${thing.id}`, who);
    const values = { role, expiresAt: until ? new Date(until) : null };
    const [after] = await store.db
      .insert(store.shares)
      .values({ thing: `${type}:${thing.id}`, who, ...values })
      .onConflictDoUpdate({ target: [store.shares.thing, store.shares.who], set: values })
      .returning();
    await authz.changed?.(before && { table: "share", ...before }, {
      table: "share",
      ...found(after),
    });
    response.json({});
  });

  app.delete(`/${type}s/:id/shares/:who`, async (request, response) => {
    const thing = found(await store[type](request.params.id));
    await must(caller(request), "share", { type, id: thing.id });
    const before = found(await store.share(`${type}:${thing.id}`, request.params.who));
    await store.db
      .delete(store.shares)
      .where(and(eq(store.shares.thing, before.thing), eq(store.shares.who, before.who)));
    await authz.changed?.({ table: "share", ...before }, undefined);
    response.json({});
  });
}

app.post("/docs/:id/comments", async (request, response) => {
  const who = caller(request);
  const doc = found(await store.doc(request.params.id));
  await must(who, "view", { type: "doc", id: doc.id });
  const [comment] = await store.db
    .insert(store.comments)
    .values({ id: request.body.id, body: request.body.body, docId: doc.id, authorId: who.id })
    .returning();
  await authz.changed?.(undefined, { table: "comment", ...found(comment) });
  response.json(comment);
});

app.delete("/comments/:id", async (request, response) => {
  const comment = found(await store.comment(request.params.id));
  await must(
    caller(request),
    "delete",
    { type: "comment", id: comment.id },
    { type: "doc", id: comment.docId },
  );
  await store.db.delete(store.comments).where(eq(store.comments.id, comment.id));
  await authz.changed?.({ table: "comment", ...comment }, undefined);
  response.json({});
});

app.post("/roles", async (request, response) => {
  const who = caller(request);
  const { companyId } = found(await store.person(who.id));
  await mustManage(who, companyId);
  const [role] = await store.db
    .insert(store.roles)
    .values({ id: request.body.id, actions: request.body.actions, companyId })
    .returning();
  await authz.changed?.(undefined, { table: "role", ...found(role) });
  response.json(role);
});

app.post("/people/:id/roles", async (request, response) => {
  const person = found(await store.person(request.params.id));
  await mustManage(caller(request), person.companyId);
  const role = found(await store.role(request.body.role));
  if (role.companyId !== person.companyId) throw new Refused(404);
  const row = { roleId: role.id, personId: person.id };
  await store.db.insert(store.roleMembers).values(row);
  await authz.changed?.(undefined, { table: "roleMember", companyId: role.companyId, ...row });
  response.json({});
});

app.delete("/people/:id/roles/:role", async (request, response) => {
  const person = found(await store.person(request.params.id));
  await mustManage(caller(request), person.companyId);
  const row = { roleId: request.params.role, personId: person.id };
  await store.db
    .delete(store.roleMembers)
    .where(
      and(eq(store.roleMembers.roleId, row.roleId), eq(store.roleMembers.personId, row.personId)),
    );
  await authz.changed?.({ table: "roleMember", companyId: person.companyId, ...row }, undefined);
  response.json({});
});

app.post("/teams/:id/members", async (request, response) => {
  const team = found(await store.team(request.params.id));
  await mustManage(caller(request), team.companyId);
  const person = found(await store.person(request.body.person));
  if (person.companyId !== team.companyId) throw new Refused(404);
  const row = { teamId: team.id, personId: person.id };
  await store.db.insert(store.teamMembers).values(row);
  await authz.changed?.(undefined, { table: "teamMember", ...row });
  response.json({});
});

app.delete("/teams/:id/members/:person", async (request, response) => {
  const team = found(await store.team(request.params.id));
  await mustManage(caller(request), team.companyId);
  const row = { teamId: team.id, personId: request.params.person };
  await store.db
    .delete(store.teamMembers)
    .where(
      and(eq(store.teamMembers.teamId, row.teamId), eq(store.teamMembers.personId, row.personId)),
    );
  await authz.changed?.({ table: "teamMember", ...row }, undefined);
  response.json({});
});

app.use(
  (error: Error, _request: Request, response: express.Response, _next: express.NextFunction) => {
    if (!(error instanceof Refused)) console.error(error);
    response.status(error instanceof Refused ? error.status : 500).json({ error: error.message });
  },
);

await store.reset();
await authz.start();
app.listen(Number(process.env.PORT ?? 55400), "127.0.0.1");
