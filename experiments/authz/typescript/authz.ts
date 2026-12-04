import type { Row } from "./store.ts";

export const docActions = ["view", "edit", "delete", "publish", "share", "lock"] as const;
export type DocAction = (typeof docActions)[number];
export type Action = DocAction | "add" | "manage";

/** A person, or an agent acting for them that may only do what `only` lists. */
export type Who = { id: string; only?: string[] };
export type Thing = { type: "doc" | "folder" | "comment" | "company"; id: string };

/** Everything the app asks of an authorization tool. One file in tools/ per tool. */
export interface Authz {
  /** The app has started, or its data was reset. */
  start(): Promise<void>;
  can(who: Who, action: Action, thing: Thing): Promise<boolean>;
  /** Which buttons to show on a doc. */
  allowed(who: Who, doc: string): Promise<DocAction[]>;
  /** The docs someone can see. */
  docs(who: Who): Promise<string[]>;
  /** The people who can see a doc. */
  people(doc: string): Promise<string[]>;
  /** The app changed a row. Only tools that keep their own copy of the data need to know. */
  changed?(before: Row | undefined, after: Row | undefined): Promise<void>;
}
