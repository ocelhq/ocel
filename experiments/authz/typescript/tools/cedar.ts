import { readFile } from "node:fs/promises";
import {
  type EntityJson,
  type EntityUid,
  isAuthorized,
  policySetTextToParts,
  type TemplateLink,
  templateToJson,
  validate,
} from "@cedar-policy/cedar-wasm/nodejs";
import { type Action, type Authz, docActions, type Thing, type Who } from "../authz.ts";
import * as store from "../store.ts";

const read = (name: string) =>
  readFile(new URL(`../../policies/cedar/${name}`, import.meta.url), "utf8");

const schema = await read("schema.cedarschema");
const staticPolicies = await read("policies.cedar");
const parts = policySetTextToParts(await read("templates.cedar"));
if (parts.type === "failure") throw new Error(parts.errors[0]?.message);
const templates = Object.fromEntries(
  parts.policy_templates.map((template) => {
    const answer = templateToJson(template);
    if (answer.type === "failure") throw new Error(answer.errors[0]?.message);
    return [answer.json.annotations?.id ?? "", template];
  }),
);

/** A typo in a field or an action is caught here, before anyone asks anything. */
function checkPolicies() {
  const answer = validate({ schema, policies: { staticPolicies, templates } });
  const error = answer.type === "failure" ? answer.errors[0] : answer.validationErrors[0]?.error;
  if (error) throw new Error(error.message);
}

const uid = (type: string, id: string) => ({ type, id });
const types: Record<string, string> = {
  person: "Person",
  team: "Team",
  folder: "Folder",
  doc: "Doc",
  comment: "Comment",
  company: "Company",
};
const ref = (ref: string) => {
  const [type = "", id = ""] = ref.split(":");
  return uid(types[type] ?? "", id);
};

/** Cedar stores nothing. The app loads what the question might need: the person, and the folder tree. */
async function load(who: Who) {
  const me = await store.person(who.id);
  if (!me) return undefined;
  const { teams, shares, owns, roles } = await store.held(who.id);
  const company = uid("Company", me.companyId);

  const entities: EntityJson[] = [
    {
      uid: uid("Person", me.id),
      attrs: { company: { __entity: company }, role: me.role },
      parents: [
        ...teams.map((team) => uid("Team", team)),
        ...roles.map((role) => uid("Role", role.id)),
      ],
    },
    ...(await store.foldersIn(me.companyId)).map((folder) => ({
      uid: uid("Folder", folder.id),
      attrs: {},
      parents: [folder.parentId ? uid("Folder", folder.parentId) : company],
    })),
  ];

  const links: TemplateLink[] = [];
  const link = (templateId: string, principal: EntityUid, resource: EntityUid) =>
    links.push({
      templateId,
      newId: `${templateId}-${links.length}`,
      values: { "?principal": principal, "?resource": resource },
    });
  for (const folder of owns) {
    link("owner", uid("Person", me.id), uid("Folder", folder.id));
    link("owner_comments", uid("Person", me.id), uid("Folder", folder.id));
  }
  for (const share of shares) {
    link(share.role, ref(share.who), ref(share.thing));
    if (share.role === "editor") link("editor_comments", ref(share.who), ref(share.thing));
  }
  for (const role of roles) {
    for (const action of role.actions) {
      link(`can_${action}`, uid("Role", role.id), uid("Company", role.companyId));
      if (action === "edit") {
        link("can_edit_comments", uid("Role", role.id), uid("Company", role.companyId));
      }
    }
  }
  return { who, entities, links };
}

const docEntity = (doc: store.Doc): EntityJson => ({
  uid: uid("Doc", doc.id),
  attrs: {
    company: { __entity: uid("Company", doc.companyId) },
    author: { __entity: uid("Person", doc.authorId) },
    published: doc.status === "published",
    locked: doc.locked,
  },
  parents: [uid("Folder", doc.folderId)],
});

async function entities({ type, id }: Thing): Promise<EntityJson[]> {
  const comment = type === "comment" ? await store.comment(id) : undefined;
  const doc = type === "doc" ? await store.doc(id) : comment && (await store.doc(comment.docId));
  return [
    ...(doc ? [docEntity(doc)] : []),
    ...(comment
      ? [
          {
            uid: uid("Comment", id),
            attrs: {
              doc: { __entity: uid("Doc", comment.docId) },
              author: { __entity: uid("Person", comment.authorId) },
            },
            parents: [uid("Doc", comment.docId)],
          },
        ]
      : []),
  ];
}

function ask(
  { who, entities, links }: NonNullable<Awaited<ReturnType<typeof load>>>,
  action: Action,
  thing: Thing,
  loaded: EntityJson[],
) {
  const answer = isAuthorized({
    principal: uid("Person", who.id),
    action: uid("Action", action),
    resource: uid(types[thing.type] ?? "", thing.id),
    context: { action, ...(who.only ? { only: who.only } : {}) },
    schema,
    validateRequest: true,
    policies: { staticPolicies, templates, templateLinks: links },
    entities: [...entities, ...loaded],
  });
  if (answer.type === "failure") throw new Error(answer.errors[0]?.message);
  return answer.response.decision === "allow";
}

async function can(who: Who, action: Action, thing: Thing) {
  const [me, loaded] = await Promise.all([load(who), entities(thing)]);
  return !!me && ask(me, action, thing, loaded);
}

export default {
  async start() {
    checkPolicies();
  },
  can,
  async allowed(who, id) {
    const thing = { type: "doc", id } as const;
    const [me, loaded] = await Promise.all([load(who), entities(thing)]);
    return me ? docActions.filter((action) => ask(me, action, thing, loaded)) : [];
  },
  /** There is no "what can they see?", so every doc in the company is loaded and checked. */
  async docs(who) {
    const me = await load(who);
    const person = await store.person(who.id);
    if (!me || !person) return [];
    const docs = await store.docsIn(person.companyId);
    return docs
      .filter((doc) => ask(me, "view", { type: "doc", id: doc.id }, [docEntity(doc)]))
      .map((doc) => doc.id);
  },
  async people(id) {
    const doc = await store.doc(id);
    const ids = doc ? await store.colleagues(doc.companyId) : [];
    const sees = await Promise.all(ids.map((who) => can({ id: who }, "view", { type: "doc", id })));
    return ids.filter((_, i) => sees[i]);
  },
} satisfies Authz;
