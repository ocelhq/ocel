import { GRPC } from "@cerbos/grpc";
import { PlanKind, queryPlanToDrizzle } from "@cerbos/orm-drizzle";
import { type Authz, docActions, type Thing, type Who } from "../authz.ts";
import * as store from "../store.ts";

const cerbos = new GRPC("127.0.0.1:55454", { tls: false });

/** Cerbos knows nothing about the app. Every question carries the person and the thing. */
async function principal(id: string) {
  const me = await store.facts(id);
  return me && { id, roles: [me.role], attr: { ...me } };
}

async function resource({ type: kind, id }: Thing) {
  switch (kind) {
    case "company":
      return { kind, id };
    case "folder": {
      const folder = await store.folder(id);
      return folder && { kind, id, attr: { ...folder } };
    }
    case "doc": {
      const doc = await store.doc(id);
      return doc && { kind, id, attr: { ...doc } };
    }
    case "comment": {
      const comment = await store.comment(id);
      const doc = comment && (await store.doc(comment.docId));
      return doc && { kind, id, attr: { ...doc, writtenBy: comment.authorId } };
    }
  }
}

/** A rule can't see which action was asked for, so the app checks what an agent may do. */
const agentCan = (who: Who, action: string) => !who.only || who.only.includes(action);

async function can(who: Who, action: string, thing: Thing) {
  if (!agentCan(who, action)) return false;
  const [me, what] = await Promise.all([principal(who.id), resource(thing)]);
  return !!me && !!what && cerbos.isAllowed({ principal: me, resource: what, action });
}

export default {
  async start() {},
  can,
  async allowed(who, id) {
    const [me, doc] = await Promise.all([principal(who.id), resource({ type: "doc", id })]);
    if (!me || !doc) return [];
    const answer = await cerbos.checkResource({
      principal: me,
      resource: doc,
      actions: [...docActions],
    });
    return docActions.filter((action) => agentCan(who, action) && answer.isAllowed(action));
  },
  /** Cerbos answers with the conditions that are left, and the adapter makes them a where clause. */
  async docs(who) {
    const me = await principal(who.id);
    if (!me || !agentCan(who, "view")) return [];
    const queryPlan = await cerbos.planResources({
      principal: me,
      resource: { kind: "doc" },
      action: "view",
    });
    const plan = queryPlanToDrizzle({ queryPlan, table: store.docs });
    if (plan.kind === PlanKind.ALWAYS_DENIED) return [];
    const rows = await store.db
      .select({ id: store.docs.id })
      .from(store.docs)
      .where(plan.kind === PlanKind.CONDITIONAL ? plan.filter : undefined);
    return rows.map((row) => row.id);
  },
  async people(id) {
    const doc = await store.doc(id);
    const ids = doc ? await store.colleagues(doc.companyId) : [];
    const sees = await Promise.all(ids.map((who) => can({ id: who }, "view", { type: "doc", id })));
    return ids.filter((_, i) => sees[i]);
  },
} satisfies Authz;
