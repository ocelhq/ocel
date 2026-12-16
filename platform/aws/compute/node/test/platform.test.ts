import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { mkdtempSync } from "node:fs";
import { get } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { beforeEach, test } from "node:test";

import { trackWork } from "../src/background.ts";
import { bucketStore } from "../src/bucket.ts";
import { cloudfront } from "../src/cloudfront.ts";
import { sign } from "../src/request.ts";

beforeEach(() => {
  process.env.AWS_ACCESS_KEY_ID = "AKIAIOSFODNN7EXAMPLE";
  process.env.AWS_SECRET_ACCESS_KEY = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY";
  process.env.AWS_SESSION_TOKEN = "";
});

test("a request is signed as the AWS documentation signs it", async () => {
  const url = new URL("https://examplebucket.s3.amazonaws.com/test.txt");
  const request = { service: "s3", region: "us-east-1", method: "GET", url, headers: { range: "bytes=0-9" } };
  const { authorization } = await sign(request, new Date("2013-05-24T00:00:00Z"));
  assert.match(authorization ?? "", /Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41$/);
});

test("a file is read and written as the bucket answers", async (t) => {
  const asked: { url: string; method?: string; headers: Record<string, string> }[] = [];
  const answers: Response[] = [];
  t.mock.method(globalThis, "fetch", async (url: URL, { method, headers }: RequestInit) => {
    asked.push({ url: String(url), method, headers: headers as Record<string, string> });
    return answers.shift();
  });
  const store = bucketStore("files", "eu-west-1", "shop/web/");

  answers.push(new Response("hello", { headers: { etag: '"1"' } }));
  assert.deepEqual(await store.read("a b/[c]"), { body: Buffer.from("hello"), version: '"1"' });
  assert.equal(asked[0]?.url, "https://files.s3.eu-west-1.amazonaws.com/shop/web/a%20b/%5Bc%5D");

  answers.push(new Response(null, { status: 304 }), new Response("", { status: 404 }));
  assert.equal(await store.read("a", { version: '"1"' }), "unchanged");
  assert.equal(asked[1]?.headers["if-none-match"], '"1"');
  assert.equal(await store.read("a"), undefined);

  answers.push(new Response(), new Response("", { status: 412 }), new Response("", { status: 503 }), new Response());
  assert.equal(await store.write("a", Buffer.from("x"), { version: undefined }), true);
  assert.equal(asked[3]?.headers["if-none-match"], "*");
  assert.equal(await store.write("a", Buffer.from("x"), { version: '"1"' }), false);
  assert.equal(asked[4]?.headers["if-match"], '"1"');
  assert.equal(await store.write("a", Buffer.from("x")), true);

  answers.push(new Response("<Error><Message>Access Denied</Message></Error>", { status: 403 }));
  await assert.rejects(store.read("a"), /reading a: 403 Access Denied/);
});

test("cached pages are cleared by tag", async (t) => {
  let body = "";
  t.mock.method(globalThis, "fetch", async (_: URL, request: RequestInit) => {
    body = Buffer.from(request.body as Uint8Array).toString();
    return new Response("", { status: 201 });
  });
  await cloudfront("E123").clear(["one", "two"]);
  assert.match(body, /<Items><Path>#one<\/Path><Path>#two<\/Path><\/Items><Quantity>2<\/Quantity>/);
});

test("the function is told when the work it left running is done", async (t) => {
  const socketPath =
    process.platform === "win32"
      ? `\\\\.\\pipe\\ocel-${randomUUID()}`
      : join(mkdtempSync(join(tmpdir(), "ocel-")), "background");
  const { waitUntil, server } = trackWork(socketPath);
  t.after(() => server.close());
  const told = () => new Promise<void>((resolve) => get({ socketPath }, (res) => res.resume().on("end", resolve)));
  await told();

  const order: string[] = [];
  const first = Promise.withResolvers<void>();
  const second = Promise.withResolvers<void>();
  waitUntil(first.promise.finally(() => waitUntil(second.promise)));
  const answered = told().then(() => order.push("told"));
  first.reject(new Error("work may fail"));
  setTimeout(() => {
    order.push("done");
    second.resolve();
  }, 50);
  await answered;
  assert.deepEqual(order, ["done", "told"]);
});
