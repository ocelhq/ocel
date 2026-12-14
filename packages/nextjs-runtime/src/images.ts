import { createHash } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import type { Store } from "@ocel-internal/platform";
import type { NextConfigRuntime } from "next/dist/server/config-shared.js";
import type * as ImageOptimizer from "next/dist/server/image-optimizer.js";
import type { CachedRouteKind } from "next/dist/server/response-cache/index.js";

import { type ImageConfig, imagePath } from "./app.ts";
import { currentAnswer } from "./cdn.ts";
import type { Next } from "./next.ts";

type Optimized = {
  body: Buffer;
  extension: string;
  etag: string;
  upstreamEtag: string;
  maxAge: number;
  madeAt: number;
};
type Params = Exclude<ReturnType<typeof ImageOptimizer.ImageOptimizerCache.validateParams>, { errorMessage: string }>;
type Original = Parameters<typeof ImageOptimizer.imageOptimizer>[0];
type TransformOptions = Parameters<typeof ImageOptimizer.imageOptimizer>[2];
type Handle = (req: IncomingMessage, res: ServerResponse) => Promise<unknown>;

const invalidImageMessage = '"url" parameter is valid but internal response is invalid';

export type SendImage = (req: IncomingMessage, res: ServerResponse, query: URLSearchParams) => Promise<void>;

export function createImages(
  config: ImageConfig,
  store: Store,
  next: Next,
  handle: Handle,
  waitUntil: (work: Promise<unknown>) => void,
): SendImage {
  const optimizer = () => next.imageOptimizer;
  const inProgress = new Map<string, Promise<Optimized>>();

  const readParams = (req: IncomingMessage, query: Record<string, string | string[]>) =>
    optimizer().ImageOptimizerCache.validateParams(req, query, config as unknown as NextConfigRuntime, false);

  const fetchOriginal = async (href: string, from: IncomingMessage, redirects: number): Promise<Original> => {
    const { ImageError, fetchExternalImage } = optimizer();
    const { dangerouslyAllowLocalIP, maximumResponseBody } = config.images;
    if (!href.startsWith("/")) return fetchExternalImage(href, dangerouslyAllowLocalIP, maximumResponseBody, redirects);

    const { req, res } = next.mockRequest({ url: href, headers: forwarded(from) });
    await handle(req, res);
    await res.hasStreamed;
    const location = String(res.getHeader("location") ?? "");
    if (res.statusCode >= 300 && res.statusCode < 400 && location) {
      if (redirects === 0) throw new ImageError(508, invalidImageMessage);
      const params = readParams(from, { url: location, w: String(config.images.deviceSizes[0]), q: "75" });
      if ("errorMessage" in params) throw new ImageError(400, params.errorMessage);
      return fetchOriginal(params.href, from, redirects - 1);
    }
    if (res.statusCode !== 200) throw new ImageError(res.statusCode, invalidImageMessage);
    const buffer = Buffer.concat(res.buffers);
    if (buffer.length === 0) throw new ImageError(400, invalidImageMessage);
    if (buffer.length > maximumResponseBody) throw new ImageError(413, invalidImageMessage);
    return {
      buffer,
      contentType: String(res.getHeader("content-type") ?? ""),
      cacheControl: String(res.getHeader("cache-control") ?? ""),
      etag: createHash("sha256").update(buffer).digest("base64url"),
    };
  };

  const optimize = async (params: Params, key: string, req: IncomingMessage, previous?: Optimized) => {
    const original = await fetchOriginal(params.href, req, config.images.maximumRedirects);
    const options = optimizer().getImageOptimizerTransformOptions?.(config) ?? config;
    const image = await optimizer().imageOptimizer(original, params, options as TransformOptions, {
      previousCacheEntry: previous && {
        value: { kind: "IMAGE" as CachedRouteKind.IMAGE, buffer: previous.body, ...previous },
        cacheControl: { revalidate: previous.maxAge, expire: undefined },
      },
    });
    const optimized: Optimized = {
      body: image.buffer,
      extension: next.extensionOf(image.contentType) ?? "",
      etag: image.etag,
      upstreamEtag: image.upstreamEtag,
      maxAge: image.maxAge,
      madeAt: Date.now(),
    };
    waitUntil(store.write(key, encode(optimized)));
    return optimized;
  };

  const optimizeOnce = (key: string, work: () => Promise<Optimized>) => {
    const running = inProgress.get(key) ?? work().finally(() => inProgress.delete(key));
    inProgress.set(key, running);
    return running;
  };

  const find = async (key: string): Promise<Optimized | undefined> => {
    const stored = await store.read(key);
    return stored && stored !== "unchanged" ? decode(stored.body) : undefined;
  };

  return async (req, res, query) => {
    const params = readParams(req, Object.fromEntries(listed(query)));
    if ("errorMessage" in params) return explain(res, 400, params.errorMessage);

    const key = optimizer().ImageOptimizerCache.getCacheKey(params);
    const found = await find(key);
    const isStale = found !== undefined && Date.now() > found.madeAt + found.maxAge * 1000;
    const making = !found || isStale ? optimizeOnce(key, () => optimize(params, key, req, found)) : undefined;
    if (found && making) waitUntil(making);
    try {
      const image = found ?? (await making);
      if (!image) return;
      const answer = currentAnswer();
      if (answer) answer.page = { key: imagePath, tags: [], since: image.madeAt, isCurrent: true };
      optimizer().sendResponse(
        req,
        res,
        params.href,
        image.extension,
        image.body,
        image.etag,
        params.isStatic,
        found ? (isStale ? "STALE" : "HIT") : "MISS",
        config.images,
        image.maxAge,
        false,
      );
    } catch (error) {
      if (!(error instanceof optimizer().ImageError)) throw error;
      explain(res, error.statusCode, error.message);
    }
  };
}

function forwarded({ headers }: IncomingMessage): Record<string, string | string[]> {
  const names = ["host", "x-forwarded-host", "x-forwarded-proto"];
  return Object.fromEntries(names.flatMap((name) => (headers[name] ? [[name, headers[name]]] : [])));
}

function explain(res: ServerResponse, status: number, message: string): void {
  res.statusCode = status;
  res.end(message);
}

function* listed(query: URLSearchParams): Iterable<[string, string | string[]]> {
  for (const name of new Set(query.keys())) {
    const [first = "", ...rest] = query.getAll(name);
    yield [name, rest.length > 0 ? [first, ...rest] : first];
  }
}

function encode({ body, ...details }: Optimized): Buffer {
  return Buffer.concat([Buffer.from(`${JSON.stringify(details)}\n`), body]);
}

function decode(stored: Buffer): Optimized {
  const end = stored.indexOf("\n");
  return { ...JSON.parse(stored.toString("utf8", 0, end)), body: stored.subarray(end + 1) };
}
