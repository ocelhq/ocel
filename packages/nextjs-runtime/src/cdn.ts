import { AsyncLocalStorage } from "node:async_hooks";
import { createHash } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";
import { setTimeout as wait } from "node:timers/promises";

import type { Cdn } from "@ocel-internal/platform";

import { now } from "./outside-render.ts";
import type { RevalidatedTags } from "./revalidated-tags.ts";

const sharedHeader = "x-ocel-shared";
const tagHeader = "cache-tag";
const everyPage = "pages";
const mostTagsOnAPage = 50;
const mostTagsAtOnce = 20;
const mergeWindow = 50;
const oneYear = 31_536_000;
const alwaysRevalidate = "public, max-age=0, must-revalidate";

export type Page = { key: string; tags: string[]; since: number; isCurrent: boolean; neverChanges?: boolean };

export class Answer {
  readonly startedAt = now();
  readonly isShared: boolean;
  page?: Page;
  proxyRan = false;
  isLoadingShell = false;

  constructor(isShared: boolean) {
    this.isShared = isShared;
  }
}

const answers = new AsyncLocalStorage<Answer>();

export const currentAnswer = () => answers.getStore();

export async function answerWith(
  req: IncomingMessage,
  res: ServerResponse,
  tags: RevalidatedTags,
  handle: (isShared: boolean) => Promise<void>,
): Promise<Answer> {
  const answer = new Answer(req.headers[sharedHeader] !== undefined);
  delete req.headers[sharedHeader];
  if (req.socket) {
    const writeHead = res.writeHead;
    res.writeHead = ((...args: Parameters<typeof writeHead>) => {
      if (answer.isLoadingShell || (!answer.isShared && isNextjsLifetime(res)))
        res.setHeader("cache-control", alwaysRevalidate);
      else if (answer.isShared) setCdnHeaders(res, answer, tags);
      return writeHead.apply(res, args);
    }) as typeof writeHead;
  }
  await answers.run(answer, () => handle(answer.isShared));
  return answer;
}

function setCdnHeaders(res: ServerResponse, { page, proxyRan }: Answer, tags: RevalidatedTags): void {
  const header = cacheControl(res);
  if (/no-store|private/.test(header)) return;
  const named = page && [everyPage, page.key, ...page.tags];
  const isStale = res.getHeader("x-nextjs-cache") === "STALE";
  if (!named || proxyRan || named.length > mostTagsOnAPage || (isOutdated(page, tags) && !isStale)) {
    if (isNextjsLifetime(res)) res.setHeader("cache-control", alwaysRevalidate);
    else if (/max-?age|public/.test(header)) res.setHeader("cache-control", withLifetime(header, 0));
    return;
  }
  res.setHeader(tagHeader, named.map(cdnTag).join(","));
  const lifetime = page.neverChanges ? oneYear : Number(/s-maxage=(\d+)/.exec(header)?.[1] ?? 0);
  if (lifetime === 0) return;
  const age = lifetime >= oneYear ? 0 : Math.floor((now() - page.since) / 1000);
  const kept = isNextjsLifetime(res) ? "public, max-age=0" : header;
  res.setHeader("cache-control", withLifetime(kept, isStale ? 1 : Math.max(1, lifetime - age)));
}

const cacheControl = (res: ServerResponse) => String(res.getHeader("cache-control") ?? "");

const isNextjsLifetime = (res: ServerResponse) =>
  /^s-maxage=\d+(, stale-while-revalidate(=\d+)?)?$/.test(cacheControl(res));

const isOutdated = (page: Page, tags: RevalidatedTags) =>
  !page.isCurrent || tags.isExpired(page.tags, page.since) || tags.isStale(page.tags, page.since);

function withLifetime(header: string, seconds: number): string {
  const replaced = seconds > 1 ? /^s-maxage=/ : /^(s-maxage|stale-while-revalidate)=/;
  const kept = header
    .split(",")
    .map((part) => part.trim())
    .filter((part) => part && !replaced.test(part));
  return [...kept, `s-maxage=${seconds}`].join(", ");
}

const cdnTag = (tag: string) => createHash("sha256").update(tag).digest("base64url").slice(0, 16);

export type Clear = (tags: string[]) => void;

export function createClear(cdn: Cdn | undefined, waitUntil: (work: Promise<unknown>) => void): Clear {
  const waiting = new Set<string>();
  let clearing: Promise<void> | undefined;

  const clearWaiting = async (cdn: Cdn) => {
    await wait(mergeWindow);
    while (waiting.size > 0) {
      const tags = waiting.size > mostTagsAtOnce ? [everyPage] : [...waiting];
      waiting.clear();
      await cdn.clear(tags.map(cdnTag)).catch((error) => console.error(`clearing ${tags} from the CDN:`, error));
    }
  };

  return (tags) => {
    if (!cdn || tags.length === 0) return;
    for (const tag of tags) waiting.add(tag);
    clearing ??= clearWaiting(cdn).finally(() => {
      clearing = undefined;
    });
    waitUntil(clearing);
  };
}
