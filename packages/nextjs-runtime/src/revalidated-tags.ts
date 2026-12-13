import { AsyncLocalStorage } from "node:async_hooks";
import { setTimeout as wait } from "node:timers/promises";

import type { Store } from "@ocel-internal/platform";

export type Revalidated = { stale?: number; expired?: number };
export type Durations = { expire?: number };

const file = "revalidated-tags.json";
const checkAfter = 2_000;
const longestCheck = 3_000;
const attempts = 8;
const mostTags = 10_000;

type Saved = { before: number; tags: Record<string, Revalidated> };

const outsideAnyRender = AsyncLocalStorage.snapshot();

export class RevalidatedTags {
  readonly #store: Store;
  readonly #nextTags: Map<string, Revalidated>;
  readonly #onSaved: (tags: string[]) => void;
  #known: Saved = { before: 0, tags: {} };
  #version: string | undefined;
  #checkedAt = 0;
  #checking: Promise<void> | undefined;
  #isSaved = true;
  #saving: Promise<void> | undefined;

  constructor(store: Store, nextTags: Map<string, Revalidated>, onSaved: (tags: string[]) => void) {
    this.#store = store;
    this.#nextTags = nextTags;
    this.#onSaved = onSaved;
  }

  check(): Promise<void> {
    if (Date.now() - this.#checkedAt < checkAfter) return this.#checking ?? Promise.resolve();
    this.#checkedAt = Date.now();
    const checking = this.checkNow().then(() => {
      this.#checking = undefined;
    });
    this.#checking = checking;
    return checking;
  }

  async checkNow(): Promise<boolean> {
    const load = outsideAnyRender(() => this.#load()).then(
      () => true,
      (error) => {
        console.error("reading revalidated tags:", error);
        return false;
      },
    );
    const giveUp = new AbortController();
    const tooLong = wait(longestCheck, false, { signal: giveUp.signal }).catch(() => false);
    const isCurrent = await Promise.race([load, tooLong]);
    giveUp.abort();
    return isCurrent;
  }

  async revalidate(tags: string[], durations?: Durations): Promise<void> {
    if (tags.length === 0) return;
    const now = Date.now();
    const expired = durations?.expire === undefined ? undefined : now + durations.expire * 1000;
    const record = durations ? { stale: now, expired } : { expired: now };
    for (const tag of tags) this.#learn(tag, record);
    this.#isSaved = false;
    this.#saving ??= outsideAnyRender(() => this.#save()).finally(() => {
      this.#saving = undefined;
    });
    await this.#saving;
    this.#onSaved(tags);
  }

  isExpired(tags: string[], since: number): boolean {
    const now = Date.now();
    return (
      since < this.#known.before ||
      tags.some((tag) => {
        const expired = this.#known.tags[tag]?.expired;
        return expired !== undefined && expired > since && expired <= now;
      })
    );
  }

  isStale(tags: string[], since: number): boolean {
    return tags.some((tag) => (this.#known.tags[tag]?.stale ?? 0) > since);
  }

  expiredAt(tags: string[]): number {
    return Math.max(this.#known.before, ...tags.map((tag) => this.#known.tags[tag]?.expired ?? 0));
  }

  #learn(tag: string, record: Revalidated): void {
    this.#known.tags[tag] = latest(this.#known.tags[tag], record);
    this.#nextTags.set(tag, latest(this.#nextTags.get(tag), record));
  }

  async #load(): Promise<void> {
    const stored = await this.#store.read(file, this.#version ? { version: this.#version } : undefined);
    if (stored === "unchanged") return;
    const saved: Saved = stored ? JSON.parse(stored.body.toString("utf8")) : { before: 0, tags: {} };
    this.#version = stored?.version;
    this.#known.before = Math.max(this.#known.before, saved.before);
    for (const [tag, record] of Object.entries(saved.tags)) this.#learn(tag, record);
  }

  async #save(): Promise<void> {
    await wait(0);
    for (let attempt = 1; !this.#isSaved; attempt++) {
      this.#isSaved = true;
      let cause: unknown = "it kept changing";
      const saved = await this.#saveOnce().catch((error) => {
        cause = error;
        return false;
      });
      if (saved) continue;
      this.#isSaved = false;
      this.#version = undefined;
      if (attempt >= attempts) throw new Error(`couldn't save ${file}`, { cause });
      await wait(Math.random() * 50 * 2 ** attempt);
    }
  }

  async #saveOnce(): Promise<boolean> {
    await this.#load();
    const replacing = { version: this.#version };
    return this.#store.write(file, Buffer.from(JSON.stringify(this.#trimmed())), replacing);
  }

  #trimmed(): Saved {
    const tags = Object.entries(this.#known.tags);
    if (tags.length <= mostTags) return this.#known;
    const newestFirst = tags.sort(([, a], [, b]) => newest(b) - newest(a));
    const [, dropped] = newestFirst[mostTags / 2] as [string, Revalidated];
    this.#known = {
      before: Math.max(this.#known.before, Math.min(newest(dropped), Date.now())),
      tags: Object.fromEntries(newestFirst.slice(0, mostTags / 2)),
    };
    return this.#known;
  }
}

const newest = ({ stale = 0, expired = 0 }: Revalidated) => Math.max(stale, expired);

function latest(a: Revalidated | undefined, b: Revalidated): Revalidated {
  const later = (one?: number, other?: number) =>
    one === undefined || other === undefined ? (one ?? other) : Math.max(one, other);
  return { stale: later(a?.stale, b.stale), expired: later(a?.expired, b.expired) };
}
