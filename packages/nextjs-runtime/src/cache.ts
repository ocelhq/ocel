import type { Store } from "@ocel-internal/platform";

import { fetchPath, packEntry, pagePath, resultPath, unpackEntry } from "./cache-entry.ts";
import { currentAnswer } from "./cdn.ts";
import type { Lifetime, Next } from "./next.ts";
import { now } from "./outside-render.ts";
import type { Durations, RevalidatedTags } from "./revalidated-tags.ts";
import { inFolder } from "./storage.ts";

const memoryLifetime = 2_000;
const tagsHeader = "x-next-cache-tags";
const memorySize = 50 * 1024 * 1024;

type Value = { kind: string; headers?: Record<string, unknown>; tags?: string[]; [field: string]: unknown };
type Entry = { lastModified: number; value: Value | null; cacheControl?: Lifetime };
type GetContext = { kind: string; isFallback?: boolean; tags?: string[]; softTags?: string[] };
type SetContext = { fetchCache?: boolean; tags?: string[]; cacheControl?: Lifetime };

export type CacheHandlers = { FetchCache: unknown; DefaultCache: unknown; RemoteCache: unknown };

export const cacheHandlers = Symbol.for("@next/cache-handlers");

export function createCache(release: Store, tags: RevalidatedTags, next: Next) {
  const entries = recentEntries(inFolder(release, "cache"));
  const rememberLifetime = (key: string, { cacheControl }: Entry) => {
    if (cacheControl) next.rememberLifetime(key.replace(/(\/index)?\/?$/, "") || "/", cacheControl);
  };
  const onNode = {
    FetchCache: fetchCache(entries, tags, { onPage: rememberLifetime }),
    DefaultCache: { ...next.memoryCache(memorySize), ...tagMethods(tags) },
    RemoteCache: remoteCache(inFolder(release, "cache"), tags),
  };
  const onEdge = { FetchCache: fetchCache(entries, tags, { staleIsMissing: true }) };
  return { onNode, onEdge };
}

type Entries = {
  read(path: string, isCurrent: (entry: Entry) => boolean): Promise<Entry | undefined>;
  write(path: string, entry: Entry): Promise<void>;
};

function recentEntries(store: Store): Entries {
  const recent = new Map<string, { at: number; entry: Promise<Entry | undefined> }>();
  const keep = (path: string, entry: Promise<Entry | undefined>) => {
    const time = now();
    for (const [old, { at }] of recent) {
      if (time - at < memoryLifetime) break;
      recent.delete(old);
    }
    recent.delete(path);
    recent.set(path, { at: time, entry });
    return entry;
  };
  return {
    async read(path, isCurrent) {
      const kept = recent.get(path);
      if (kept && now() - kept.at < memoryLifetime) {
        const entry = await kept.entry;
        if (!entry || isCurrent(entry)) return entry;
      }
      const reading = store.read(path).then((stored) => {
        return stored && stored !== "unchanged" ? unpackEntry<Entry>(stored.body) : undefined;
      });
      reading.catch(() => recent.delete(path));
      return keep(path, reading);
    },
    async write(path, entry) {
      keep(path, Promise.resolve(entry));
      await store.write(path, packEntry(entry));
    },
  };
}

type Options = { staleIsMissing?: boolean; onPage?: (key: string, entry: Entry) => void };

function fetchCache(entries: Entries, tags: RevalidatedTags, { staleIsMissing, onPage }: Options) {
  const check = async (isFetch: boolean) => {
    if (!isFetch && currentAnswer()?.isShared) return tags.checkNow();
    await tags.check();
    return true;
  };
  return class OcelCache {
    async get(key: string, context: GetContext): Promise<Entry | null> {
      const isFetch = context.kind === "FETCH";
      try {
        const isCurrent = await check(isFetch);
        const requested = [...(context.tags ?? []), ...(context.softTags ?? [])];
        const named = (entry: Entry) => (isFetch ? requested : tagsOf(entry.value));
        const isExpired = (entry: Entry) => tags.isExpired(named(entry), entry.lastModified);
        const isStale = (entry: Entry) => tags.isStale(named(entry), entry.lastModified);
        const path = isFetch ? fetchPath(key) : pagePath(key);
        const entry = await entries.read(path, (kept) => !isExpired(kept) && !isStale(kept));
        if (!entry || isExpired(entry) || (staleIsMissing && isStale(entry))) return null;
        if (!isFetch) {
          onPage?.(key, entry);
          describePage(key, entry, entry.lastModified, isCurrent);
          const answer = currentAnswer();
          if (answer && context.isFallback && entry.value?.kind === "PAGES") answer.isLoadingShell = true;
        }
        return { ...entry };
      } catch (error) {
        console.error(`reading ${key} from the cache:`, error);
        return null;
      }
    }

    async set(key: string, value: Value | null, context: SetContext): Promise<void> {
      const isFetch = context.fetchCache || value?.kind === "FETCH";
      if (isFetch) {
        const named = value && { ...value, tags: context.tags ?? [] };
        return entries.write(fetchPath(key), { lastModified: now(), value: named });
      }
      const entry = { lastModified: now(), value, cacheControl: context.cacheControl };
      await entries.write(pagePath(key), entry);
      describePage(key, entry, currentAnswer()?.startedAt ?? entry.lastModified, await check(isFetch));
    }

    revalidateTag(revalidated: string | string[], durations?: Durations): Promise<void> {
      return tags.revalidate([revalidated].flat(), durations);
    }

    resetRequestCache(): void {}
  };
}

function describePage(key: string, entry: Entry, since: number, isCurrent: boolean): void {
  const answer = currentAnswer();
  if (answer) answer.page = { key, tags: tagsOf(entry.value), since, isCurrent };
}

export function tagsOf(value: Value | null): string[] {
  const header = value?.headers?.[tagsHeader];
  return typeof header === "string" ? header.split(",") : [];
}

const tagMethods = (tags: RevalidatedTags) => ({
  refreshTags: () => tags.check(),
  getExpiration: async (named: string[]) => tags.expiredAt(named),
  updateTags: (named: string[], durations?: Durations) => tags.revalidate(named, durations),
});

type CachedResult = {
  value: ReadableStream<Uint8Array>;
  tags: string[];
  stale: number;
  timestamp: number;
  expire: number;
  revalidate: number;
};

function remoteCache(store: Store, tags: RevalidatedTags) {
  const writing = new Map<string, Promise<void>>();
  const write = async (path: string, pending: Promise<CachedResult>) => {
    const { value, ...result } = await pending;
    if (result.expire === 0) return;
    const body = Buffer.from(await new Response(value).arrayBuffer());
    await store.write(path, packEntry({ result, body: { bytes: body } }));
  };
  return {
    async get(key: string): Promise<CachedResult | undefined> {
      const path = resultPath(key);
      try {
        await writing.get(path);
        const stored = await store.read(path);
        if (!stored || stored === "unchanged") return undefined;
        const { result, body } = unpackEntry<{ result: Omit<CachedResult, "value">; body: { bytes: Buffer } }>(
          stored.body,
        );
        if (now() > result.timestamp + result.expire * 1000) return undefined;
        if (tags.isExpired(result.tags, result.timestamp)) return undefined;
        const revalidate = tags.isStale(result.tags, result.timestamp) ? -1 : result.revalidate;
        return { ...result, revalidate, value: new Blob([new Uint8Array(body.bytes)]).stream() };
      } catch (error) {
        console.error("reading a remote cache entry:", error);
        return undefined;
      }
    },
    async set(key: string, pending: Promise<CachedResult>): Promise<void> {
      const path = resultPath(key);
      const written = write(path, pending).catch((error) => console.error("writing a remote cache entry:", error));
      writing.set(path, written);
      await written;
      if (writing.get(path) === written) writing.delete(path);
    },
    ...tagMethods(tags),
  };
}
