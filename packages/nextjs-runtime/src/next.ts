import type { IncomingMessage, ServerResponse } from "node:http";
import { createRequire } from "node:module";
import { join } from "node:path";
import { Duplex } from "node:stream";
import type { UrlWithParsedQuery } from "node:url";

import type * as BodyStreams from "next/dist/server/body-streams.js";
import type * as ImageOptimizer from "next/dist/server/image-optimizer.js";
import type * as MemoryCache from "next/dist/server/lib/cache-handlers/default.js";
import type * as Lifetimes from "next/dist/server/lib/incremental-cache/shared-cache-controls.external.js";
import type * as Tags from "next/dist/server/lib/incremental-cache/tags-manifest.external.js";
import type * as MockRequest from "next/dist/server/lib/mock-request.js";
import type * as ProxyRequest from "next/dist/server/lib/router-utils/proxy-request.js";
import type * as Headers from "next/dist/server/lib/server-ipc/utils.js";
import type * as ServeStatic from "next/dist/server/serve-static.js";
import type * as Sandbox from "next/dist/server/web/sandbox/sandbox.js";

export const usedNextModules = [
  "next/dist/compiled/compression",
  "next/dist/server/node-environment",
  "next/dist/server/body-streams",
  "next/dist/server/lib/cache-handlers/default",
  "next/dist/server/lib/incremental-cache/shared-cache-controls.external",
  "next/dist/server/lib/incremental-cache/tags-manifest.external",
  "next/dist/server/lib/mock-request",
  "next/dist/server/lib/router-utils/proxy-request",
  "next/dist/server/lib/server-ipc/utils",
] as const;

export const usedImageModules = ["next/dist/server/image-optimizer", "next/dist/server/serve-static"] as const;
export const usedEdgeModules = ["next/dist/server/web/sandbox/sandbox"] as const;

export type Lifetime = Parameters<Lifetimes.SharedCacheControls["set"]>[1];
type EdgeParams = Omit<Parameters<typeof Sandbox.getRuntimeContext>[0], "request" | "useCache">;

type MockedRequest = {
  req: IncomingMessage;
  res: ServerResponse & { hasStreamed: Promise<boolean>; buffers: Buffer[] };
};

export type Next = {
  require: NodeJS.Require;
  compress(req: IncomingMessage, res: ServerResponse): void;
  removeInternalHeaders(headers: IncomingMessage["headers"]): void;
  replayableBody: typeof BodyStreams.getCloneableBody;
  edgeContext(params: EdgeParams): ReturnType<typeof Sandbox.getRuntimeContext>;
  memoryCache: typeof MemoryCache.createDefaultCacheHandler;
  rememberLifetime(page: string, lifetime: Lifetime): void;
  revalidatedTags: typeof Tags.tagsManifest;
  mockRequest(request: { url: string; headers: Record<string, string | string[]> }): MockedRequest;
  imageOptimizer: typeof ImageOptimizer;
  extensionOf: typeof ServeStatic.getExtension;
  forward(
    req: IncomingMessage,
    res: ServerResponse,
    url: UrlWithParsedQuery,
    timeoutMs: number | undefined,
  ): Promise<unknown>;
};

type Compression = () => (req: IncomingMessage, res: ServerResponse, next: () => void) => void;

function stopCompressing(res: ServerResponse): void {
  const compressor: unknown = res.on("drain", () => {});
  if (compressor !== res && compressor instanceof Duplex) compressor.destroy();
}

export function loadNext(projectDir: string): Next {
  const require = createRequire(join(projectDir, "package.json"));
  require("next/dist/server/node-environment");
  const load = <T>(module: (typeof usedNextModules | typeof usedEdgeModules | typeof usedImageModules)[number]) =>
    require(module) as T;
  const compression = load<Compression>("next/dist/compiled/compression")();
  return {
    require,
    compress(req, res) {
      compression(req, res, () => {});
      res.once("close", () => {
        if (!res.writableFinished) stopCompressing(res);
      });
    },
    get removeInternalHeaders() {
      return load<typeof Headers>("next/dist/server/lib/server-ipc/utils").filterInternalHeaders;
    },
    get replayableBody() {
      return load<typeof BodyStreams>("next/dist/server/body-streams").getCloneableBody;
    },
    edgeContext(params) {
      const { getRuntimeContext } = load<typeof Sandbox>("next/dist/server/web/sandbox/sandbox");
      return getRuntimeContext({ ...params, useCache: true } as Parameters<typeof getRuntimeContext>[0]);
    },
    get memoryCache() {
      return load<typeof MemoryCache>("next/dist/server/lib/cache-handlers/default").createDefaultCacheHandler;
    },
    rememberLifetime(page, lifetime) {
      const { SharedCacheControls } = load<typeof Lifetimes>(
        "next/dist/server/lib/incremental-cache/shared-cache-controls.external",
      );
      SharedCacheControls.prototype.set(page, lifetime);
    },
    get revalidatedTags() {
      return load<typeof Tags>("next/dist/server/lib/incremental-cache/tags-manifest.external").tagsManifest;
    },
    mockRequest(request) {
      const { createRequestResponseMocks } = load<typeof MockRequest>("next/dist/server/lib/mock-request");
      return createRequestResponseMocks(request) as unknown as MockedRequest;
    },
    get imageOptimizer() {
      return load<typeof ImageOptimizer>("next/dist/server/image-optimizer");
    },
    get extensionOf() {
      return load<typeof ServeStatic>("next/dist/server/serve-static").getExtension;
    },
    forward(req, res, url, timeoutMs) {
      const { proxyRequest } = load<typeof ProxyRequest>("next/dist/server/lib/router-utils/proxy-request");
      return proxyRequest(req, res, url, undefined, undefined, timeoutMs);
    },
  };
}
