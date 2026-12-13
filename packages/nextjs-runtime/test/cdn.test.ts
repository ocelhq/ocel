import assert from "node:assert/strict";
import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { test } from "node:test";
import { setTimeout as wait } from "node:timers/promises";

import type { Store } from "@ocel-internal/platform";

import { type Answer, answerWith, createClear, currentAnswer, type Page } from "../src/cdn.ts";
import { RevalidatedTags } from "../src/revalidated-tags.ts";

const emptyStore: Store = { read: async () => undefined, write: async () => true };
const aPage: Page = { key: "/blog", tags: ["posts"], since: 0, isCurrent: true };

type Case = { page?: Partial<Page>; header?: string; stale?: boolean; proxyRan?: boolean; shared?: boolean };

async function ask(tags: RevalidatedTags, { page, header, stale, proxyRan, shared = true }: Case) {
  const handle = async (_: IncomingMessage, res: ServerResponse) => {
    const answer = currentAnswer() as Answer;
    if (page) answer.page = { ...aPage, since: Date.now(), ...page };
    if (proxyRan) answer.proxyRan = true;
    if (header) res.setHeader("cache-control", header);
    if (stale) res.setHeader("x-nextjs-cache", "STALE");
    res.end("hello");
  };
  const server = createServer((req, res) => answerWith(req, res, tags, () => handle(req, res)));
  await new Promise<void>((resolve) => server.listen(0, resolve));
  const { port } = server.address() as AddressInfo;
  const { headers } = await fetch(`http://localhost:${port}`, { headers: shared ? { "x-ocel-shared": "1" } : {} });
  server.close();
  return { kept: headers.get("cache-control"), tags: headers.get("cache-tag")?.split(",").length };
}

test("the CDN is told how long it may keep an answer", async () => {
  const unchanged = new RevalidatedTags(emptyStore, new Map(), () => {});
  const revalidated = new RevalidatedTags(emptyStore, new Map(), () => {});
  await revalidated.revalidate(["posts"]);
  const before = Date.now() - 10_000;
  const hour = "s-maxage=3600, stale-while-revalidate=31532400";

  const cases: [string, Case, Awaited<ReturnType<typeof ask>>, RevalidatedTags?][] = [
    ["a page", { page: {}, header: hour }, { kept: "public, max-age=0, s-maxage=3600", tags: 3 }],
    [
      "a page rendered a while ago",
      { page: { since: before }, header: "s-maxage=60" },
      { kept: "public, max-age=0, s-maxage=50", tags: 3 },
    ],
    [
      "a page kept for good",
      { page: { since: 0 }, header: "s-maxage=31536000" },
      { kept: "public, max-age=0, s-maxage=31536000", tags: 3 },
    ],
    [
      "a stale page",
      { page: { since: 0 }, header: hour, stale: true },
      { kept: "public, max-age=0, s-maxage=1", tags: 3 },
    ],
    [
      "a static file",
      { page: { neverChanges: true }, header: "public, max-age=0" },
      { kept: "public, max-age=0, s-maxage=31536000", tags: 3 },
    ],
    [
      "a private answer",
      { page: { neverChanges: true }, header: "private, no-store" },
      { kept: "private, no-store", tags: undefined },
    ],
    [
      "an answer the proxy had a say in",
      { page: {}, header: hour, proxyRan: true },
      { kept: "public, max-age=0, must-revalidate", tags: undefined },
    ],
    [
      "an answer that isn't a page",
      { header: "public, max-age=60" },
      { kept: "public, max-age=60, s-maxage=0", tags: undefined },
    ],
    [
      "a page with more tags than a CDN takes",
      { page: { tags: Array.from({ length: 49 }, String) }, header: hour },
      { kept: "public, max-age=0, must-revalidate", tags: undefined },
    ],
    [
      "a page whose tags couldn't be checked",
      { page: { isCurrent: false }, header: hour },
      { kept: "public, max-age=0, must-revalidate", tags: undefined },
    ],
    [
      "a page revalidated since",
      { page: { since: before }, header: hour },
      { kept: "public, max-age=0, must-revalidate", tags: undefined },
      revalidated,
    ],
    [
      "an answer for one visitor",
      { page: {}, header: hour, shared: false },
      { kept: "public, max-age=0, must-revalidate", tags: undefined },
    ],
  ];
  for (const [name, given, want, tags = unchanged] of cases) assert.deepEqual(await ask(tags, given), want, name);
});

test("what is revalidated together is cleared together", async () => {
  const cleared: string[][] = [];
  const clear = createClear({ clear: async (tags) => void cleared.push(tags) }, () => {});
  clear(["a", "b"]);
  clear(["b", "c"]);
  await wait(100);
  clear(Array.from({ length: 21 }, String));
  await wait(100);
  assert.deepEqual(
    cleared.map((tags) => tags.length),
    [3, 1],
  );
});

test("a clear that fails doesn't stop the next one", async (t) => {
  t.mock.method(console, "error", () => {});
  let calls = 0;
  const cdn = { clear: () => (++calls === 1 ? Promise.reject(new Error("throttled")) : Promise.resolve()) };
  const clear = createClear(cdn, () => {});
  clear(["a"]);
  await wait(100);
  clear(["b"]);
  await wait(100);
  assert.equal(calls, 2);
});
