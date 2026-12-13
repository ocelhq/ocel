import { createReadStream } from "node:fs";
import { stat } from "node:fs/promises";
import type { IncomingMessage, ServerResponse } from "node:http";
import { join } from "node:path";
import type { Readable } from "node:stream";
import { pipeline } from "node:stream/promises";

import type { StaticFile } from "./app.ts";

export type StoredFile = { size: number; etag: string; read(range?: Range): Readable };
export type Files = (path: string) => Promise<StoredFile | undefined>;
export type Range = { start: number; end: number };

export function filesIn(dir: string): Files {
  return async (path) => {
    const file = join(dir, path);
    const info = await stat(file).catch(() => undefined);
    if (!info?.isFile()) return undefined;
    return {
      size: info.size,
      etag: `"${info.size.toString(16)}-${Math.trunc(info.mtimeMs).toString(16)}"`,
      read: (range) => createReadStream(file, range),
    };
  };
}

export async function sendFile(
  req: IncomingMessage,
  res: ServerResponse,
  file: StaticFile,
  stored: StoredFile,
): Promise<void> {
  if (!res.hasHeader("cache-control")) {
    res.setHeader("cache-control", file.page ? "public, max-age=0, must-revalidate" : "public, max-age=0");
  }
  res.setHeader("content-type", file.type);
  res.setHeader("etag", stored.etag);
  res.setHeader("accept-ranges", "bytes");

  if (res.statusCode === 200 && isFresh(req.headers["if-none-match"], stored.etag)) {
    res.statusCode = 304;
    res.removeHeader("content-type");
    res.end();
    return;
  }

  const range = res.statusCode === 200 ? requestedRange(req, stored) : undefined;
  if (range === "unsatisfiable") {
    res.statusCode = 416;
    res.setHeader("content-range", `bytes */${stored.size}`);
    res.end();
    return;
  }
  if (range) {
    res.statusCode = 206;
    res.setHeader("content-range", `bytes ${range.start}-${range.end}/${stored.size}`);
  }
  res.setHeader("content-length", range ? range.end - range.start + 1 : stored.size);
  if (req.method === "HEAD" || stored.size === 0) {
    res.end();
    return;
  }
  await pipeline(stored.read(range), res);
}

const weak = (etag: string) => etag.trim().replace(/^W\//, "");

function isFresh(ifNoneMatch: string | undefined, etag: string): boolean {
  return ifNoneMatch?.split(",").some((one) => one.trim() === "*" || weak(one) === weak(etag)) ?? false;
}

function requestedRange(req: IncomingMessage, { size, etag }: StoredFile): Range | "unsatisfiable" | undefined {
  const ifRange = req.headers["if-range"];
  if (ifRange && ifRange !== etag) return undefined;
  const match = /^bytes=(\d*)-(\d*)$/.exec(req.headers.range ?? "");
  if (!match || (!match[1] && !match[2])) return undefined;
  const start = match[1] ? Number(match[1]) : Math.max(size - Number(match[2]), 0);
  const end = match[1] && match[2] ? Math.min(Number(match[2]), size - 1) : size - 1;
  return start > end ? "unsatisfiable" : { start, end };
}
