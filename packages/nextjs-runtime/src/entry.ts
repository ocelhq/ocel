import type { IncomingMessage, ServerResponse } from "node:http";
import { join } from "node:path";

import type { App, EdgeEntry, Entry, NodeEntry } from "./app.ts";
import { origin, send, webHeaders, webRequest } from "./http.ts";
import type { Next } from "./next.ts";

export type Context = {
  url?: string;
  waitUntil(work: Promise<unknown>): void;
  requestMeta: Record<string, unknown>;
};

type Handle = (req: IncomingMessage, res: ServerResponse, context: Context) => Promise<unknown>;
type HandleRequest = (request: Request, context: Context & { signal: AbortSignal }) => Promise<Response>;

export type Entries = {
  handle(entry: Entry): Promise<Handle>;
  handleRequest(entry: Entry): Promise<HandleRequest>;
};

type PrepareEdge = (context: Record<symbol, unknown>) => void;

export function loadEntries(app: App, next: Next, prepareEdge: PrepareEdge): Entries {
  const { root } = app;
  const loaded = new Map<Entry, Promise<unknown>>();
  const once = <T>(entry: Entry, load: () => Promise<T>) => {
    const loading = loaded.get(entry) ?? load();
    loaded.set(entry, loading);
    return loading as Promise<T>;
  };

  const loadNode = async (entry: NodeEntry) => {
    const { handler } = (await next.require(join(root, entry.file))) as { handler: Handle & HandleRequest };
    return handler;
  };
  const load = (entry: Entry) =>
    once<Handle | HandleRequest>(entry, () =>
      entry.runtime === "edge" ? loadEdge(app, entry, next, prepareEdge) : loadNode(entry),
    );

  return {
    async handle(entry) {
      const handler = await load(entry);
      if (entry.runtime === "nodejs") return handler as Handle;
      return async (req, res, context) => {
        const request = webRequest(
          edgeUrl(req, context),
          { method: req.method, headers: webHeaders(req.headers), body: req },
          res,
        );
        await send(await (handler as HandleRequest)(request, { ...context, signal: request.signal }), res);
      };
    },
    async handleRequest(entry) {
      return (await load(entry)) as HandleRequest;
    },
  };
}

function edgeUrl(req: IncomingMessage, { url, requestMeta }: Context): string {
  const asked = new URL(String(requestMeta.initURL ?? `${origin(req)}${req.url}`));
  if (url) asked.search = new URL(url, asked).search;
  return asked.href;
}

type EdgeExports = { [name: string]: unknown; default?: AnswerSandbox };
type AnswerSandbox = (asked: {
  request: Record<string, unknown>;
}) => Promise<{ response: Response; waitUntil: Promise<unknown> }>;

function fromWebpack(
  { basePath, i18n, trailingSlash }: App,
  answer: AnswerSandbox | undefined,
): HandleRequest | undefined {
  if (!answer) return undefined;
  return async ({ url, method, headers, body, signal }, { waitUntil }) => {
    const nextConfig = { basePath, i18n, trailingSlash };
    const request = { url, method, headers: Object.fromEntries(headers), nextConfig, body, signal, waitUntil };
    const result = await answer({ request });
    waitUntil(result.waitUntil);
    return result.response;
  };
}

async function loadEdge(app: App, entry: EdgeEntry, next: Next, prepareEdge: PrepareEdge): Promise<HandleRequest> {
  const { root, deploymentId } = app;
  const listed = (files: Record<string, string>) =>
    Object.entries(files).map(([name, file]) => ({ name, filePath: join(root, file) }));
  const { context } = await next.edgeContext({
    name: entry.key,
    paths: entry.scripts.map((script) => join(root, script)),
    edgeFunctionEntry: { assets: listed(entry.assets), wasm: listed(entry.wasm), env: entry.env },
    distDir: root,
    clientAssetToken: deploymentId,
  });
  prepareEdge(context);
  const exported: EdgeExports | undefined = await context._ENTRIES?.[entry.key];
  const handler = (exported?.[entry.handler] as HandleRequest | undefined) ?? fromWebpack(app, exported?.default);
  if (!handler) throw new Error(`the build has no edge entry ${entry.key}`);
  return (request, requestContext) => handler(new context.Request(request.url, request), requestContext);
}
