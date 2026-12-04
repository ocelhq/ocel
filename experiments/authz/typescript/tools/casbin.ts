import { fileURLToPath } from "node:url";
import { type Enforcer, newEnforcer } from "casbin";
import { type Authz, docActions, type Thing, type Who } from "../authz.ts";
import * as store from "../store.ts";

const model = fileURLToPath(new URL("../../policies/casbin/model.conf", import.meta.url));

type Rule = ["p" | "g" | "g2", ...string[]];

const allow = (who: string, thing: string, actions: string[], why: string, until = ""): Rule[] =>
  actions.map((action) => ["p", who, thing, action, why, until, "allow"]);
const deny = (who: string, thing: string, actions: string[], why: string): Rule[] =>
  actions.map((action) => ["p", who, thing, action, why, "", "deny"]);

/** Every row of the app becomes rules, and they all live in this process's memory. */
function rules(row: store.Row | undefined): Rule[] {
  switch (row?.table) {
    case "person": {
      const person = `person:${row.id}`;
      const company = `company:${row.companyId}`;
      return [
        ["g", person, `${row.role}:${row.companyId}`],
        ["g", person, `everyone:${row.companyId}`],
        ...allow(`admin:${row.companyId}`, company, [...docActions, "add", "manage"], "admin"),
      ];
    }
    case "teamMember":
      return [["g", `person:${row.personId}`, `team:${row.teamId}`]];
    case "folder": {
      const parent = row.parentId ? `folder:${row.parentId}` : `company:${row.companyId}`;
      return [
        ["g2", `folder:${row.id}`, parent],
        ...allow(
          `person:${row.ownerId}`,
          `folder:${row.id}`,
          ["view", "edit", "share", "add"],
          "owner",
        ),
      ];
    }
    case "doc": {
      const doc = `doc:${row.id}`;
      const author = `person:${row.authorId}`;
      return [
        ["g2", doc, `folder:${row.folderId}`],
        ...allow(author, doc, ["view", "edit", "delete", "share"], "author"),
        ...deny(author, doc, ["publish"], "author"),
        ...(row.status === "published"
          ? allow(`member:${row.companyId}`, doc, ["view"], "published")
          : []),
        ...(row.locked ? deny(`everyone:${row.companyId}`, doc, ["edit", "delete"], "locked") : []),
      ];
    }
    case "comment":
      return [
        ["g2", `comment:${row.id}`, `doc:${row.docId}`],
        ...allow(`person:${row.authorId}`, `comment:${row.id}`, ["edit"], "author"),
      ];
    case "share": {
      const actions = row.role === "editor" ? ["view", "edit", "add"] : ["view"];
      return allow(row.who, row.thing, actions, "share", row.expiresAt?.toISOString());
    }
    case "role":
      return allow(`role:${row.id}`, `company:${row.companyId}`, row.actions, "role");
    case "roleMember":
      return [["g", `person:${row.personId}`, `role:${row.roleId}`]];
    default:
      return [];
  }
}

let enforcer: Enforcer;

async function add([type, ...rule]: Rule) {
  if (type === "p") await enforcer.addPolicy(...rule);
  else await enforcer.addNamedGroupingPolicy(type, ...rule);
}

async function remove([type, ...rule]: Rule) {
  if (type === "p") await enforcer.removePolicy(...rule);
  else await enforcer.removeNamedGroupingPolicy(type, ...rule);
}

async function can(who: Who, action: string, thing: Thing) {
  if (who.only && !who.only.includes(action)) return false;
  // Deleting a comment takes its author, or anyone who can edit the doc it's in.
  const asked = thing.type === "comment" ? "edit" : action;
  return enforcer.enforce(`person:${who.id}`, `${thing.type}:${thing.id}`, asked);
}

export default {
  async start() {
    enforcer = await newEnforcer(model);
    await enforcer.addFunction(
      "notEnded",
      (until: string) => !until || new Date(until) > new Date(),
    );
    for (const rule of (await store.everything()).flatMap(rules)) await add(rule);
  },
  async changed(before, after) {
    const [old, now] = [rules(before), rules(after)];
    const missing = (from: Rule[]) => (rule: Rule) => !from.some((r) => r.join() === rule.join());
    for (const rule of old.filter(missing(now))) await remove(rule);
    for (const rule of now.filter(missing(old))) await add(rule);
  },
  can,
  async allowed(who, id) {
    const allowed = await Promise.all(
      docActions.map((action) => can(who, action, { type: "doc", id })),
    );
    return docActions.filter((_, i) => allowed[i]);
  },
  /** There is no "what can they see?", so every doc in the company is checked. */
  async docs(who) {
    const me = await store.person(who.id);
    if (!me) return [];
    const ids = (await store.docsIn(me.companyId)).map((doc) => doc.id);
    const sees = await Promise.all(ids.map((id) => can(who, "view", { type: "doc", id })));
    return ids.filter((_, i) => sees[i]);
  },
  async people(id) {
    const doc = await store.doc(id);
    if (!doc) return [];
    const ids = await store.colleagues(doc.companyId);
    const sees = await Promise.all(ids.map((who) => can({ id: who }, "view", { type: "doc", id })));
    return ids.filter((_, i) => sees[i]);
  },
} satisfies Authz;
