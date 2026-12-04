import { eq, or, type SQL, sql } from "drizzle-orm";
import {
  type Action,
  type Authz,
  type DocAction,
  docActions,
  type Thing,
  type Who,
} from "../authz.ts";
import * as store from "../store.ts";

function canFolder(me: store.Facts, action: Action, folder: store.Folder) {
  if (me.companyId !== folder.companyId) return false;
  if (me.role === "admin" || me.owns.includes(folder.id)) return true;
  if (action === "share") return false;
  if (me.editsFolders.includes(folder.id)) return true;
  return action === "view" && me.viewsFolders.includes(folder.id);
}

function canDoc(me: store.Facts, action: Action, doc: store.Doc): boolean {
  if (me.companyId !== doc.companyId) return false;
  if (doc.locked && (action === "edit" || action === "delete")) return false;
  if (action === "publish" && doc.authorId === me.id) return false;
  if (me.role === "admin" || me.actions.includes(action)) return true;

  const author = doc.authorId === me.id;
  const owner = me.owns.includes(doc.folderId);
  const editor = me.editsDocs.includes(doc.id) || me.editsFolders.includes(doc.folderId);
  const viewer = me.viewsDocs.includes(doc.id) || me.viewsFolders.includes(doc.folderId);
  switch (action) {
    case "view":
      return (
        author || owner || editor || viewer || (doc.status === "published" && me.role === "member")
      );
    case "edit":
      return author || owner || editor;
    case "share":
      return author || owner;
    case "delete":
      return author;
    default:
      return false;
  }
}

/** The same rule as `canDoc` for "view", written again for the database. */
function visible(me: store.Facts): SQL | undefined {
  const docs = store.docs;
  const mine = sql`${docs.companyId} = ${me.companyId}`;
  if (me.role === "admin" || me.actions.includes("view")) return mine;
  const folders = [...me.owns, ...me.editsFolders, ...me.viewsFolders];
  return sql`${mine} and (${or(
    eq(docs.authorId, me.id),
    sql`${docs.folderId} = any(${sql.param(folders)})`,
    sql`${docs.id} = any(${sql.param([...me.editsDocs, ...me.viewsDocs])})`,
    me.role === "member" ? eq(docs.status, "published") : undefined,
  )})`;
}

async function can(who: Who, action: Action, thing: Thing): Promise<boolean> {
  if (who.only && !who.only.includes(action)) return false;
  const me = await store.facts(who.id);
  if (!me) return false;
  switch (thing.type) {
    case "company":
      return me.companyId === thing.id && me.role === "admin";
    case "folder": {
      const folder = await store.folder(thing.id);
      return !!folder && canFolder(me, action, folder);
    }
    case "doc": {
      const doc = await store.doc(thing.id);
      return !!doc && canDoc(me, action, doc);
    }
    case "comment": {
      const comment = await store.comment(thing.id);
      const doc = comment && (await store.doc(comment.docId));
      return !!doc && (comment.authorId === me.id || canDoc(me, "edit", doc));
    }
  }
}

export default {
  async start() {},
  can,
  async allowed(who, id) {
    const [me, doc] = await Promise.all([store.facts(who.id), store.doc(id)]);
    if (!me || !doc) return [];
    return docActions.filter(
      (action: DocAction) => (!who.only || who.only.includes(action)) && canDoc(me, action, doc),
    );
  },
  async docs(who) {
    const me = await store.facts(who.id);
    if (!me) return [];
    const rows = await store.db.select({ id: store.docs.id }).from(store.docs).where(visible(me));
    return rows.map((row) => row.id);
  },
  async people(id) {
    const doc = await store.doc(id);
    const ids = doc ? await store.colleagues(doc.companyId) : [];
    const sees = await Promise.all(
      ids.map((id) => can({ id }, "view", { type: "doc", id: doc!.id })),
    );
    return ids.filter((_, i) => sees[i]);
  },
} satisfies Authz;
