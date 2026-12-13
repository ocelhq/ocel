import type { IncomingMessage, ServerResponse } from "node:http";

import type { Stored } from "@ocel-internal/platform";

import type { StaticFile } from "./app.ts";

type Range = { start: number; end: number };

export function sendFile(req: IncomingMessage, res: ServerResponse, file: StaticFile, { body, version }: Stored): void {
  const etag = `"${version}"`;
  if (!res.hasHeader("cache-control")) {
    res.setHeader("cache-control", file.page ? "public, max-age=0, must-revalidate" : "public, max-age=0");
  }
  res.setHeader("content-type", file.type);
  res.setHeader("etag", etag);
  res.setHeader("accept-ranges", "bytes");

  if (res.statusCode === 200 && isFresh(req.headers["if-none-match"], etag)) {
    res.statusCode = 304;
    res.removeHeader("content-type");
    res.end();
    return;
  }

  const range = res.statusCode === 200 ? requestedRange(req, body.byteLength, etag) : undefined;
  if (range === "unsatisfiable") {
    res.statusCode = 416;
    res.setHeader("content-range", `bytes */${body.byteLength}`);
    res.end();
    return;
  }
  if (range) {
    res.statusCode = 206;
    res.setHeader("content-range", `bytes ${range.start}-${range.end}/${body.byteLength}`);
  }
  const sent = range ? body.subarray(range.start, range.end + 1) : body;
  res.setHeader("content-length", sent.byteLength);
  res.end(req.method === "HEAD" ? undefined : sent);
}

const weak = (etag: string) => etag.trim().replace(/^W\//, "");

function isFresh(ifNoneMatch: string | undefined, etag: string): boolean {
  return ifNoneMatch?.split(",").some((one) => one.trim() === "*" || weak(one) === weak(etag)) ?? false;
}

function requestedRange(req: IncomingMessage, size: number, etag: string): Range | "unsatisfiable" | undefined {
  const ifRange = req.headers["if-range"];
  if (ifRange && ifRange !== etag) return undefined;
  const match = /^bytes=(\d*)-(\d*)$/.exec(req.headers.range ?? "");
  if (!match || (!match[1] && !match[2])) return undefined;
  const start = match[1] ? Number(match[1]) : Math.max(size - Number(match[2]), 0);
  const end = match[1] && match[2] ? Math.min(Number(match[2]), size - 1) : size - 1;
  return start > end ? "unsatisfiable" : { start, end };
}
