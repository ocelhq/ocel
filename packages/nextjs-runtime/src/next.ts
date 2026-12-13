import type { IncomingMessage, ServerResponse } from "node:http";
import { createRequire } from "node:module";
import { join } from "node:path";
import type { UrlWithParsedQuery } from "node:url";

import type * as BodyStreams from "next/dist/server/body-streams.js";
import type * as MockRequest from "next/dist/server/lib/mock-request.js";
import type * as ProxyRequest from "next/dist/server/lib/router-utils/proxy-request.js";
import type * as Headers from "next/dist/server/lib/server-ipc/utils.js";
import type * as Sandbox from "next/dist/server/web/sandbox/sandbox.js";

export const usedNextModules = [
  "next/dist/server/node-environment",
  "next/dist/server/body-streams",
  "next/dist/server/lib/mock-request",
  "next/dist/server/lib/router-utils/proxy-request",
  "next/dist/server/lib/server-ipc/utils",
] as const;

export const usedEdgeModules = ["next/dist/server/web/sandbox/sandbox"] as const;

type EdgeParams = Omit<Parameters<typeof Sandbox.getRuntimeContext>[0], "request" | "useCache">;

export type Next = {
  require: NodeJS.Require;
  removeInternalHeaders(headers: IncomingMessage["headers"]): void;
  replayableBody: typeof BodyStreams.getCloneableBody;
  edgeContext(params: EdgeParams): ReturnType<typeof Sandbox.getRuntimeContext>;
  mockRequest: typeof MockRequest.createRequestResponseMocks;
  forward(
    req: IncomingMessage,
    res: ServerResponse,
    url: UrlWithParsedQuery,
    timeoutMs: number | undefined,
  ): Promise<unknown>;
};

export function loadNext(projectDir: string): Next {
  const require = createRequire(join(projectDir, "package.json"));
  require("next/dist/server/node-environment");
  const load = <T>(module: (typeof usedNextModules | typeof usedEdgeModules)[number]) => require(module) as T;
  return {
    require,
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
    get mockRequest() {
      return load<typeof MockRequest>("next/dist/server/lib/mock-request").createRequestResponseMocks;
    },
    forward(req, res, url, timeoutMs) {
      const { proxyRequest } = load<typeof ProxyRequest>("next/dist/server/lib/router-utils/proxy-request");
      return proxyRequest(req, res, url, undefined, undefined, timeoutMs);
    },
  };
}
