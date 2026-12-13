import type { IncomingHttpHeaders, IncomingMessage, ServerResponse } from "node:http";
import { Readable } from "node:stream";
import { pipeline } from "node:stream/promises";

const setByTheServer = new Set([
  "connection",
  "content-encoding",
  "content-length",
  "date",
  "keep-alive",
  "te",
  "trailer",
  "transfer-encoding",
  "upgrade",
]);

export const hasBody = (method: string | undefined) => method !== undefined && method !== "GET" && method !== "HEAD";

const first = (value: string | string[] | undefined) =>
  String(value ?? "")
    .split(",")[0]
    ?.trim();

export function origin(req: IncomingMessage): string {
  const protocol = first(req.headers["x-forwarded-proto"]) || "http";
  const host = first(req.headers["x-forwarded-host"]) || req.headers.host || "localhost";
  return `${protocol}://${host}`;
}

export function webHeaders(headers: IncomingHttpHeaders): Headers {
  const converted = new Headers();
  for (const [name, value] of Object.entries(headers)) {
    for (const one of Array.isArray(value) ? value : [value]) {
      if (one !== undefined) converted.append(name, one);
    }
  }
  return converted;
}

export function replaceHeaders(req: IncomingMessage, headers: Headers): void {
  const replaced: IncomingHttpHeaders = Object.fromEntries(headers);
  const cookies = headers.getSetCookie();
  if (cookies.length > 0) replaced["set-cookie"] = cookies;
  req.headers = replaced;
}

export function webRequest(
  url: string,
  req: { method?: string; headers: Headers; body?: Readable },
  res: ServerResponse,
): Request {
  const aborted = new AbortController();
  res.once("close", () => {
    if (!res.writableFinished) aborted.abort();
  });
  const body =
    req.body && hasBody(req.method) ? { body: Readable.toWeb(req.body) as ReadableStream, duplex: "half" } : {};
  return new Request(url, {
    method: req.method ?? "GET",
    headers: req.headers,
    signal: aborted.signal,
    ...body,
  } as RequestInit);
}

export function setHeaders(res: ServerResponse, headers: Headers): void {
  for (const [name, value] of headers) {
    if (name !== "set-cookie") res.setHeader(name, value);
  }
  for (const cookie of headers.getSetCookie()) res.appendHeader("set-cookie", cookie);
}

export async function send(response: Response, res: ServerResponse): Promise<void> {
  const headers = new Headers(response.headers);
  if (response.body) for (const name of setByTheServer) headers.delete(name);
  res.statusCode = response.status;
  setHeaders(res, headers);
  if (!response.body || res.req.method === "HEAD") {
    await response.body?.cancel();
    res.end();
    return;
  }
  await pipeline(Readable.fromWeb(response.body as Parameters<typeof Readable.fromWeb>[0]), res);
}
