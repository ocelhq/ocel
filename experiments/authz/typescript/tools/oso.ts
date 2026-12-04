import { readFile } from "node:fs/promises";
import { type IntoFact, Oso, typedVar } from "oso-cloud";
import { type Authz, docActions, type Who } from "../authz.ts";
import * as store from "../store.ts";

/** The address and key of Oso's own dev server. The real thing is a hosted service. */
const oso = new Oso("http://127.0.0.1:55456", "e_0123456789_12345_osotesttoken01xiIn");

const types = {
  person: "Person",
  team: "Team",
  folder: "Folder",
  doc: "Doc",
  comment: "Comment",
  company: "Company",
};
const thing = (type: keyof typeof types, id: string) => ({ type: types[type], id });
const ref = (ref: string) => {
  const [type, id = ""] = ref.split(":");
  return thing(type as keyof typeof types, id);
};

function facts(row: store.Row | undefined): IntoFact[] {
  switch (row?.table) {
    case "person": {
      if (row.role === "guest") return [];
      return [["has_role", thing("person", row.id), row.role, thing("company", row.companyId)]];
    }
    case "teamMember":
      return [["in_team", thing("person", row.personId), thing("team", row.teamId)]];
    case "folder": {
      const folder = thing("folder", row.id);
      const list: IntoFact[] = [
        ["has_relation", folder, "company", thing("company", row.companyId)],
        ["has_role", thing("person", row.ownerId), "owner", folder],
      ];
      if (row.parentId)
        list.push(["has_relation", folder, "parent", thing("folder", row.parentId)]);
      return list;
    }
    case "doc": {
      const doc = thing("doc", row.id);
      const list: IntoFact[] = [
        ["has_relation", doc, "company", thing("company", row.companyId)],
        ["has_relation", doc, "folder", thing("folder", row.folderId)],
        ["has_role", thing("person", row.authorId), "author", doc],
      ];
      if (row.status === "published") list.push(["is_published", doc]);
      if (row.locked) list.push(["is_locked", doc]);
      return list;
    }
    case "comment": {
      const comment = thing("comment", row.id);
      return [
        ["has_relation", comment, "doc", thing("doc", row.docId)],
        ["has_role", thing("person", row.authorId), "author", comment],
      ];
    }
    case "share": {
      const share = [ref(row.who), row.role, ref(row.thing)] as const;
      if (!row.expiresAt) return [["shared", ...share]];
      return [["shared_until", ...share, Math.floor(row.expiresAt.getTime() / 1000)]];
    }
    case "role":
      return row.actions.map((action) => [
        "role_allows",
        { type: "CustomRole", id: row.id },
        action,
        thing("company", row.companyId),
      ]);
    case "roleMember":
      return [
        ["has_custom_role", thing("person", row.personId), { type: "CustomRole", id: row.roleId }],
      ];
    default:
      return [];
  }
}

/** What an agent may do isn't in Oso. The app checks it. */
const agentCan = (who: Who, action: string) => !who.only || who.only.includes(action);

const predicates = {
  has_role: 3,
  has_relation: 3,
  in_team: 2,
  is_published: 1,
  is_locked: 1,
  shared: 3,
  shared_until: 4,
  role_allows: 3,
  has_custom_role: 2,
};

export default {
  async start() {
    await oso.policy(
      await readFile(new URL("../../policies/oso/policy.polar", import.meta.url), "utf8"),
    );
    const all = (await store.everything()).flatMap(facts);
    await oso.batch((tx) => {
      for (const [name, size] of Object.entries(predicates)) {
        tx.delete([name, ...Array(size).fill(null)] as never);
      }
      for (const fact of all) tx.insert(fact);
    });
  },
  async changed(before, after) {
    const [gone, now] = [facts(before), facts(after)];
    if (!gone.length && !now.length) return;
    await oso.batch((tx) => {
      for (const fact of gone) tx.delete(fact);
      for (const fact of now) tx.insert(fact);
    });
  },
  async can(who, action, { type, id }) {
    return agentCan(who, action) && oso.authorize(thing("person", who.id), action, thing(type, id));
  },
  async allowed(who, id) {
    const actions: string[] = await oso.actions(thing("person", who.id), thing("doc", id));
    return docActions.filter((action) => agentCan(who, action) && actions.includes(action));
  },
  async docs(who) {
    return agentCan(who, "view") ? oso.list(thing("person", who.id), "view", "Doc") : [];
  },
  async people(id) {
    const person = typedVar("Person");
    return oso.buildQuery(["allow", person, "view", thing("doc", id)]).evaluate(person);
  },
} satisfies Authz;
