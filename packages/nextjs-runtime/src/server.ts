import type { IncomingMessage, RequestListener, ServerResponse } from "node:http";
import { join } from "node:path";
import type { Readable } from "node:stream";
import { parse } from "node:url";

import type { Platform } from "@ocel-internal/platform";

import { type App, type Entry, imagePath } from "./app.ts";
import { cacheHandlers, createCache } from "./cache.ts";
import { type Answer, answerWith, createClear, currentAnswer } from "./cdn.ts";
import { type Context, loadEntries } from "./entry.ts";
import { sendFile } from "./files.ts";
import { hasBody, origin, replaceHeaders, send, setHeaders, webHeaders, webRequest } from "./http.ts";
import { createImages } from "./images.ts";
import { loadNext } from "./next.ts";
import { storeOutsideRender } from "./outside-render.ts";
import { RevalidatedTags } from "./revalidated-tags.ts";
import { createRouter, type Decision, pageUrl } from "./router.ts";
import { inFolder } from "./storage.ts";

const neverCache = "private, no-cache, no-store, max-age=0, must-revalidate";
const routerHeaders = "rsc, next-router-state-tree, next-router-prefetch, next-router-segment-prefetch";
const currentDir = ".";

export function createHandler(app: App, platform: Platform): RequestListener {
  const waitUntil = (work: Promise<unknown>) => {
    platform.waitUntil(work.catch((error) => console.error(error)));
  };

  const next = loadNext(join(app.root, app.projectDir));
  const clear = createClear(platform.cdn, waitUntil);
  const tags = new RevalidatedTags(platform.app, next.revalidatedTags, clear);
  const release = storeOutsideRender(platform.release);
  const cache = createCache(release, tags, next);
  share(cacheHandlers, cache.onNode);
  const entries = loadEntries(app, next, (edge) => {
    edge[cacheHandlers] = cache.onEdge;
  });
  const files = inFolder(release, "static");
  const route = createRouter(app);
  const sendImage =
    app.images &&
    createImages(app.images, inFolder(platform.release, "images"), next, (req, res) => answer(req, res), waitUntil);

  const addresses = new WeakMap<IncomingMessage, string>();
  const context = (req: IncomingMessage, meta: Context["requestMeta"]): Context => {
    const { hostname, protocol } = new URL(origin(req));
    return {
      waitUntil,
      requestMeta: {
        relativeProjectDir: currentDir,
        hostname,
        initURL: addresses.get(req),
        initProtocol: protocol.slice(0, -1),
        ...routerMeta(req),
        ...meta,
      },
    };
  };

  const askProxy = async (entry: Entry, url: URL, headers: Headers, req: IncomingMessage, res: ServerResponse) => {
    const answer = currentAnswer();
    if (answer) answer.proxyRan = true;
    const body = hasBody(req.method) ? next.replayableBody(req, app.bodySizeLimit) : undefined;
    const request = webRequest(
      url.href,
      { method: req.method, headers, body: body?.cloneBodyStream() as Readable },
      res,
    );
    const handle = await entries.handleRequest(entry);
    try {
      return await handle(request, {
        waitUntil,
        signal: request.signal,
        requestMeta: { relativeProjectDir: currentDir },
      });
    } finally {
      await body?.finalize();
    }
  };

  const sendStatic = async (req: IncomingMessage, res: ServerResponse, pathname: string) => {
    const file = app.files[pathname];
    const stored = file && (await files.read(file.path));
    if (!stored || stored === "unchanged") return false;
    const answer = currentAnswer();
    if (answer) answer.page = { key: pathname, tags: [], since: Date.now(), isCurrent: true, neverChanges: true };
    if (file.page && req.headers.rsc === "1") res.appendHeader("vary", routerHeaders);
    sendFile(req, res, file, stored);
    return true;
  };

  const sendPage = async (
    req: IncomingMessage,
    res: ServerResponse,
    pathname: string,
    meta: Context["requestMeta"],
    url?: string,
  ) => {
    const entry = app.entries[app.pages[pathname] ?? ""];
    if (!entry) return false;
    const handle = await entries.handle(entry);
    await handle(req, res, { ...context(req, meta), url });
    return true;
  };

  const locale = (url = "/") => {
    const path = url.slice(app.basePath.length).split("?")[0] ?? "/";
    const found = app.i18n?.locales.find((one) => path === `/${one}` || path.startsWith(`/${one}/`));
    return found ?? app.i18n?.defaultLocale;
  };

  const sendErrorPage = async (
    req: IncomingMessage,
    res: ServerResponse,
    status: number,
    { invokeError, keepCacheControl }: { invokeError?: unknown; keepCacheControl?: boolean } = {},
  ) => {
    const language = locale(req.url);
    res.statusCode = status;
    if (!keepCacheControl) res.setHeader("cache-control", neverCache);
    const localized = language ? [`/${language}/${status}`] : [];
    const invoke = { invokeError, invokeStatus: status };
    if (status === 404 && (await sendPage(req, res, `${app.basePath}/_not-found`, invoke))) return;
    for (const page of [...localized, `/${status}`]) {
      if (await sendStatic(req, res, app.basePath + page)) return;
      if (await sendPage(req, res, app.basePath + page, invoke)) return;
    }
    if (await sendPage(req, res, `${app.basePath}/_error`, invoke)) return;
    res.setHeader("content-type", "text/plain; charset=utf-8");
    res.end(status === 404 ? "Not Found" : "Internal Server Error");
  };

  const addressBehindData = (res: ServerResponse, url: URL) => {
    const rewritten = res.getHeader("x-nextjs-rewrite");
    return rewritten ? new URL(String(rewritten), url) : pageUrl(app, url);
  };

  const pageAt = async (target: URL, asked: Headers) => {
    const headers = new Headers(asked);
    headers.delete("x-nextjs-data");
    const decision = await route(target, headers, () => Promise.resolve(continueRequest()));
    return decision.kind === "page" ? decision.page : undefined;
  };

  const sendMissing = async (req: IncomingMessage, res: ServerResponse, asked: Headers) => {
    if (app.proxy && asked.get("x-nextjs-data")) {
      const target = addressBehindData(res, new URL(req.url ?? "/", origin(req)));
      const page = await pageAt(target, asked);
      if (page) return sendEmptyData(res, page);
      if (app.basePath || !app.pages["/_not-found"]) {
        res.setHeader("cache-control", neverCache);
        return sendEmptyData(res, target.pathname, 404);
      }
    }
    const languages = app.i18n?.locales.map((language) => `${app.basePath}/${language}`) ?? [];
    const folders = [app.basePath, app.assetPath, ...languages];
    const isBundled = folders.some((folder) => req.url?.startsWith(`${folder}/_next/static/`));
    const destination = req.headers["sec-fetch-dest"];
    const wantsPage = !destination || ["document", "empty", "iframe", "frame"].includes(String(destination));
    if (isBundled || (!hasBody(req.method) && !wantsPage)) {
      res.statusCode = 404;
      res.setHeader("cache-control", neverCache);
      res.setHeader("content-type", "text/plain; charset=utf-8");
      res.end("Not Found");
      return;
    }
    await sendErrorPage(req, res, 404);
  };

  const respond = async (req: IncomingMessage, res: ServerResponse, decision: Decision) => {
    if (decision.kind === "answered") return send(withoutInternalHeaders(decision.response), res);
    setHeaders(res, decision.headers);
    keepCookies(res, decision.headers.getSetCookie());
    if (decision.kind === "redirect") return redirect(res, decision.status, decision.location);

    replaceHeaders(req, decision.requestHeaders);
    if (decision.kind === "forward") {
      return next.forward(req, res, parse(decision.url.href, true), app.externalRewriteTimeout);
    }
    if (decision.status) res.statusCode = decision.status;
    if (decision.kind === "missing") return sendMissing(req, res, decision.requestHeaders);

    const isData = app.proxy && decision.requestHeaders.get("x-nextjs-data");
    const staticPage = isData && app.files[decision.page]?.page ? decision.page.slice(app.basePath.length) || "/" : "";
    const emptyDataOf = app.emptyData[decision.page] ?? staticPage;
    if (emptyDataOf) return sendEmptyData(res, emptyDataOf);
    const isRead = !hasBody(req.method);
    if (sendImage && decision.page === app.basePath + imagePath) {
      if (isRead) return sendImage(req, res, new URL(decision.url, origin(req)).searchParams);
      res.statusCode = 405;
      res.end();
      return;
    }
    if (!isRead && decision.page in app.prerendered && !isServerAction(req)) return refuseMethod(res);
    if (app.files[decision.page]) {
      if (!isRead) return refuseMethod(res);
      if (await sendStatic(req, res, decision.page)) return;
      return sendMissing(req, res, decision.requestHeaders);
    }
    const { page, url, query, language } = decision;
    if (req.headers["x-middleware-prefetch"] && !(page in app.prerendered) && page in app.pages) {
      res.setHeader("x-matched-path", routeBehindData(app, page, language));
      res.setHeader("x-middleware-skip", "1");
      res.setHeader("cache-control", neverCache);
      res.end("{}");
      return;
    }
    if (!(await sendPage(req, res, page, { query, locale: language }, url)))
      await sendMissing(req, res, decision.requestHeaders);
  };

  const handle = async (req: IncomingMessage, res: ServerResponse) => {
    next.removeInternalHeaders(req.headers);
    const address = `${origin(req)}${req.url}`;
    addresses.set(req, address);
    if (!URL.canParse(address) || !isDecodable(req.url ?? "/")) return sendErrorPage(req, res, 400);

    const { proxy } = app;
    const decision = await route(new URL(address), webHeaders(req.headers), (url, headers) =>
      proxy ? askProxy(proxy, url, headers, req, res) : Promise.resolve(continueRequest()),
    );
    await respond(req, res, decision);
  };

  const handleOrExplain = async (req: IncomingMessage, res: ServerResponse) => {
    try {
      await handle(req, res);
    } catch (error) {
      if (isNoFallback(error)) return sendErrorPage(req, res, 404);
      console.error(error);
      if (res.headersSent) {
        res.destroy();
        return;
      }
      await sendErrorPage(req, res, 500, { invokeError: error });
    }
  };

  const answer = (req: IncomingMessage, res: ServerResponse): Promise<Answer> =>
    answerWith(req, res, tags, (isShared) => {
      if (app.compress && !isShared && req.socket) next.compress(req, res);
      return handleOrExplain(req, res);
    });

  share(Symbol.for("@next/router-server-methods"), {
    [currentDir]: {
      render404: (req: IncomingMessage, res: ServerResponse, _url: unknown, setHeaders = true) =>
        sendErrorPage(req, res, 404, { keepCacheControl: !setHeaders }),
      async revalidate({ urlPath, headers, opts }: Revalidation) {
        const { req, res } = next.mockRequest({ url: urlPath, headers });
        const { page } = await answer(req, res);
        await res.hasStreamed;
        const isSkipped = res.statusCode === 404 && opts.unstable_onlyGenerated;
        if (res.getHeader("x-nextjs-cache") !== "REVALIDATED" && res.statusCode !== 200 && !isSkipped) {
          throw new Error(`revalidating ${urlPath} answered ${res.statusCode}`);
        }
        if (page) clear([page.key]);
      },
    },
  });

  return (req, res) => {
    answer(req, res).catch((error) => {
      console.error(error);
      res.destroy();
    });
  };
}

const continueRequest = () => new Response(null, { headers: { "x-middleware-next": "1" } });

function routeBehindData(app: App, page: string, language = ""): string {
  const { pathname } = pageUrl(app, new URL(page, "http://app"));
  const route = decodeURIComponent(pathname)
    .slice(app.basePath.length)
    .replace(/(.)\/$/, "$1");
  return language && route.startsWith(`/${language}/`) ? route.slice(language.length + 1) : route;
}

function keepCookies(res: ServerResponse, cookies: string[]): void {
  if (cookies.length === 0) return;
  const setHeader = res.setHeader;
  res.setHeader = (name, value) => {
    if (name.toLowerCase() !== "set-cookie") return setHeader.call(res, name, value);
    return setHeader.call(res, name, [...new Set([...cookies, ...[value].flat().map(String)])]);
  };
}

function sendEmptyData(res: ServerResponse, page: string, status = 200): void {
  res.statusCode = status;
  res.setHeader("content-type", "application/json");
  res.setHeader("x-nextjs-matched-path", page);
  res.end("{}");
}

function routerMeta({ headers }: IncomingMessage): Context["requestMeta"] {
  if (headers.rsc !== "1") return {};
  const isPrefetchRSCRequest = headers["next-router-prefetch"] === "1";
  const segment = isPrefetchRSCRequest ? headers["next-router-segment-prefetch"] : undefined;
  return { isRSCRequest: true, isPrefetchRSCRequest, segmentPrefetchRSCRequest: segment };
}

function share(name: symbol, value: unknown): void {
  (globalThis as unknown as Record<symbol, unknown>)[name] = value;
}

type Revalidation = {
  urlPath: string;
  headers: Record<string, string | string[]>;
  opts: { unstable_onlyGenerated?: boolean };
};

function redirect(res: ServerResponse, status: number, location: string): void {
  res.statusCode = status;
  res.setHeader("location", location);
  if (status === 308) res.setHeader("refresh", `0;url=${location}`);
  res.end(location);
}

function refuseMethod(res: ServerResponse): void {
  res.statusCode = 405;
  res.setHeader("allow", ["GET", "HEAD"]);
  res.end("Method Not Allowed");
}

function isServerAction(req: IncomingMessage): boolean {
  const type = req.headers["content-type"] ?? "";
  const isForm = type.startsWith("multipart/form-data") || type === "application/x-www-form-urlencoded";
  return req.method === "POST" && (req.headers["next-action"] !== undefined || isForm);
}

function withoutInternalHeaders(response: Response): Response {
  const headers = new Headers(response.headers);
  for (const name of response.headers.keys()) if (name.startsWith("x-middleware-")) headers.delete(name);
  return new Response(response.body, { status: response.status, headers });
}

function isDecodable(path: string): boolean {
  try {
    decodeURIComponent(path.split("?")[0] ?? "");
    return true;
  } catch {
    return false;
  }
}

const isNoFallback = (error: unknown) => error instanceof Error && error.constructor.name === "NoFallbackError";
