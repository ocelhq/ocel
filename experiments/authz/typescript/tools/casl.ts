import { AbilityBuilder, createMongoAbility, type MongoAbility, subject } from "@casl/ability";
import { rulesToCondition } from "@casl/ability/extra";
import { and, eq, inArray, not, or, type SQL, sql } from "drizzle-orm";
import { type Action, type Authz, docActions, type Who } from "../authz.ts";
import * as store from "../store.ts";

type Subjects =
  | "doc"
  | "folder"
  | "comment"
  | "company"
  | "all"
  | store.Doc
  | store.Folder
  | store.Comment
  | { id: string };
type Ability = MongoAbility<[Action, Subjects]>;

const everyAction: Action[] = [...docActions, "add", "manage"];

/** "manage" means "any action" in CASL, and this app has an action with that name. */
const options = { anyAction: "any" } as const;

/** Rebuilt for every request, because it holds what this person has right now. */
async function abilityFor(who: Who): Promise<Ability> {
  const { can, cannot, build } = new AbilityBuilder<Ability>(createMongoAbility);
  const me = await store.facts(who.id);
  if (!me) return build(options);
  const { companyId } = me;

  if (me.role === "admin") {
    can("manage", "company", { id: companyId });
    can(["view", "add", "share"], "folder", { companyId });
    can([...docActions], "doc", { companyId });
  }
  if (me.role === "member") can("view", "doc", { companyId, status: "published" });
  if (me.actions.length) can(me.actions as Action[], "doc", { companyId });

  can(["view", "edit", "delete", "share"], "doc", { authorId: me.id });
  can(["view", "edit", "share"], "doc", { folderId: { $in: me.owns } });
  can(["view", "edit"], "doc", { folderId: { $in: me.editsFolders } });
  can(["view", "edit"], "doc", { id: { $in: me.editsDocs } });
  can("view", "doc", { folderId: { $in: me.viewsFolders } });
  can("view", "doc", { id: { $in: me.viewsDocs } });

  can(["view", "add", "share"], "folder", { id: { $in: me.owns } });
  can(["view", "add"], "folder", { id: { $in: me.editsFolders } });
  can("view", "folder", { id: { $in: me.viewsFolders } });

  can("delete", "comment", { authorId: me.id });

  cannot(["edit", "delete"], "doc", { locked: true });
  cannot("publish", "doc", { authorId: me.id });

  const refused = everyAction.filter((action) => who.only && !who.only.includes(action));
  if (refused.length) cannot(refused, "all");
  return build(options);
}

/** CASL has query helpers for Prisma and Mongoose. For Drizzle you write one, for the operators you use. */
function toSql(conditions: Record<string, unknown> = {}): SQL {
  const parts = Object.entries(conditions).map(([field, value]) => {
    const column = store.docs[field as keyof store.Doc];
    const list = (value as { $in?: string[] }).$in;
    return list ? inArray(column, list) : eq(column, value as string);
  });
  return and(...parts) ?? sql`true`;
}

function visibleDocs(ability: Ability): SQL {
  const where = rulesToCondition<Ability, SQL, SQL | undefined>(
    ability.rulesFor("view", "doc"),
    (rule) => {
      const condition = toSql(rule.conditions);
      return rule.inverted ? not(condition) : condition;
    },
    { and: (all) => and(...all), or: (any) => or(...any), empty: () => sql`true` },
  );
  return where ?? sql`false`;
}

export default {
  async start() {},
  async can(who, action, thing) {
    const ability = await abilityFor(who);
    switch (thing.type) {
      case "company":
        return ability.can(action, subject("company", { id: thing.id }));
      case "folder": {
        const folder = await store.folder(thing.id);
        return !!folder && ability.can(action, subject("folder", folder));
      }
      case "doc": {
        const doc = await store.doc(thing.id);
        return !!doc && ability.can(action, subject("doc", doc));
      }
      case "comment": {
        const comment = await store.comment(thing.id);
        const doc = comment && (await store.doc(comment.docId));
        return (
          !!doc &&
          (ability.can(action, subject("comment", comment)) ||
            ability.can("edit", subject("doc", doc)))
        );
      }
    }
  },
  async allowed(who, id) {
    const [ability, doc] = await Promise.all([abilityFor(who), store.doc(id)]);
    if (!doc) return [];
    return docActions.filter((action) => ability.can(action, subject("doc", doc)));
  },
  async docs(who) {
    const ability = await abilityFor(who);
    const rows = await store.db
      .select({ id: store.docs.id })
      .from(store.docs)
      .where(visibleDocs(ability));
    return rows.map((row) => row.id);
  },
  async people(id) {
    const doc = await store.doc(id);
    if (!doc) return [];
    const ids = await store.colleagues(doc.companyId);
    const abilities = await Promise.all(ids.map((id) => abilityFor({ id })));
    return ids.filter((_, i) => abilities[i]?.can("view", subject("doc", { ...doc })));
  },
} satisfies Authz;
