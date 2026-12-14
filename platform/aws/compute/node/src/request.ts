import { createHash, createHmac } from "node:crypto";
import { setTimeout as wait } from "node:timers/promises";

import { credentials } from "./credentials.ts";

const attempts = 4;
const firstRetryDelay = 100;

export type Request = {
  service: string;
  region: string;
  method: string;
  url: URL;
  headers?: Record<string, string>;
  body?: Buffer;
};

export async function send(request: Request): Promise<Response> {
  for (let attempt = 1; ; attempt++) {
    const answer = await fetch(request.url, {
      method: request.method,
      headers: await sign(request, new Date()),
      body: request.body && new Uint8Array(request.body),
    }).catch((error: unknown) => {
      if (attempt >= attempts) throw error;
    });
    if (answer && (attempt >= attempts || !isBusy(answer.status))) return answer;
    await answer?.body?.cancel();
    await wait(firstRetryDelay * 2 ** (attempt - 1) * (1 + Math.random()));
  }
}

const isBusy = (status: number) => status === 429 || status >= 500;

const sha256 = (data: string | Buffer) => createHash("sha256").update(data).digest("hex");
const hmac = (key: string | Buffer, data: string) => createHmac("sha256", key).update(data).digest();

export async function sign(request: Request, now: Date): Promise<Record<string, string>> {
  const { accessKeyId, secretAccessKey, sessionToken } = await credentials();
  const { service, region, method, url, body = Buffer.alloc(0) } = request;
  const at = now.toISOString().replace(/[-:]|\.\d+/g, "");
  const day = at.slice(0, 8);
  const headers: Record<string, string> = {
    ...request.headers,
    "x-amz-content-sha256": sha256(body),
    "x-amz-date": at,
    ...(sessionToken ? { "x-amz-security-token": sessionToken } : {}),
  };
  const signed = Object.entries({ ...headers, host: url.host }).sort(([a], [b]) => (a < b ? -1 : 1));
  const names = signed.map(([name]) => name).join(";");
  const canonical = [
    method,
    url.pathname,
    url.searchParams.toString(),
    ...signed.map(([name, value]) => `${name}:${value.trim()}`),
    "",
    names,
    headers["x-amz-content-sha256"],
  ].join("\n");
  const scope = `${day}/${region}/${service}/aws4_request`;
  const key = [day, region, service, "aws4_request"].reduce<string | Buffer>(hmac, `AWS4${secretAccessKey}`);
  const signature = hmac(key, ["AWS4-HMAC-SHA256", at, scope, sha256(canonical)].join("\n")).toString("hex");
  headers.authorization = `AWS4-HMAC-SHA256 Credential=${accessKeyId}/${scope}, SignedHeaders=${names}, Signature=${signature}`;
  return headers;
}
