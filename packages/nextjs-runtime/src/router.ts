import {
  detectDomainLocale,
  normalizeLocalePath,
  type ResolveRoutesQuery,
  resolveRoutes,
  responseToMiddlewareResult,
} from "@next/routing";

import { type App, imagePath } from "./app.ts";

export type Decision = { headers: Headers } & (
  | { kind: "answered"; response: Response }
  | { kind: "redirect"; status: number; location: string }
  | { kind: "forward"; url: URL; requestHeaders: Headers }
  | {
      kind: "page";
      page: string;
      url: string;
      query: ResolveRoutesQuery;
      params?: Params;
      language?: string;
      status?: number;
      requestHeaders: Headers;
    }
  | { kind: "missing"; status?: number; requestHeaders: Headers }
);

export type Params = Record<string, string | string[]>;

export type AskProxy = (url: URL, headers: Headers) => Promise<Response>;

const isRedirect = (status: number | undefined) => status !== undefined && status > 300 && status < 400;

export type Router = (url: URL, requestHeaders: Headers, askProxy: AskProxy) => Promise<Decision>;

type Paths = { known: string[]; aliases: Map<string, string>; languages: Languages };

export function createRouter(app: App): Router {
  const languages = createLanguages(app);
  const pathnames = [app.pages, app.files, app.emptyData].flatMap((found) => Object.keys(found));
  if (app.images) pathnames.push(app.basePath + imagePath);
  const aliases = new Map<string, string>();
  for (const pathname of pathnames) {
    for (const alias of languages.aliases(pathname)) aliases.set(alias, pathname);
  }
  for (const pathname of pathnames) aliases.delete(pathname);
  const paths = { known: [...pathnames, ...aliases.keys()], aliases, languages };

  const slashes = app.routes.beforeMiddleware.filter(isSlashRule);
  const routes = { ...app.routes, beforeMiddleware: app.routes.beforeMiddleware.filter((rule) => !isSlashRule(rule)) };
  return async (url, requestHeaders, askProxy) => {
    const location = await canonicalPath(url, requestHeaders, slashes);
    if (location) return { kind: "redirect", status: 308, location, headers: new Headers() };
    return decide({ ...app, routes }, paths, url, requestHeaders, askProxy);
  };
}

const isSlashRule = (rule: object) => "priority" in rule && rule.priority === true;

async function canonicalPath(
  url: URL,
  headers: Headers,
  beforeMiddleware: App["routes"]["beforeMiddleware"],
): Promise<string | undefined> {
  if (/\\|\/\//.test(url.pathname)) return url.pathname.replace(/[\\/]+/g, "/") + url.search;
  const { redirect, resolvedHeaders } = await resolveRoutes({
    url,
    buildId: "",
    basePath: "",
    headers,
    requestBody: new ReadableStream(),
    pathnames: [],
    routes: { beforeMiddleware, beforeFiles: [], afterFiles: [], dynamicRoutes: [], onMatch: [], fallback: [] },
    invokeMiddleware: async () => ({}),
  });
  const location = redirect?.url.href ?? resolvedHeaders?.get("location");
  return location ? relativeTo(url, location, url) : undefined;
}

async function decide(
  app: App,
  { known, aliases, languages }: Paths,
  url: URL,
  requestHeaders: Headers,
  askProxy: AskProxy,
): Promise<Decision> {
  if (url.pathname.startsWith(`${app.basePath}/_next/data/`)) requestHeaders.set("x-nextjs-data", "1");

  const routed = new URL(url);
  routed.pathname = withoutSlash(url.pathname);
  let answer: Response | undefined;
  const result = await resolveRoutes({
    url: routed,
    buildId: app.buildId,
    basePath: app.basePath,
    i18n: app.i18n,
    headers: requestHeaders,
    requestBody: new ReadableStream(),
    pathnames: known,
    routes: app.routes,
    async invokeMiddleware({ headers }) {
      answer = await askProxy(pageUrl(app, url), headers);
      const result = responseToMiddlewareResult(answer, headers, url);
      requestHeaders = result.requestHeaders ?? requestHeaders;
      if (result.rewrite?.origin === url.origin) {
        result.rewrite.pathname = languages.prefix(withoutSlash(result.rewrite.pathname), url.hostname);
      }
      return result;
    },
  });

  const headers = result.resolvedHeaders ?? new Headers();
  if (result.middlewareResponded && answer) return { kind: "answered", response: answer, headers };
  if (result.externalRewrite) {
    const target = result.externalRewrite;
    if (!answer?.headers.has("x-middleware-rewrite")) addQuery(target, url);
    return { kind: "forward", url: target, headers, requestHeaders };
  }

  const status = result.redirect?.status ?? result.status;
  const location = headers.get("location") ?? result.redirect?.url.toString();
  if (status && isRedirect(status) && location) {
    headers.delete("location");
    if (answer) return { kind: "redirect", status, location: relativeTo(url, location), headers };
    return { kind: "redirect", status, location: relativeTo(url, location, url), headers: new Headers() };
  }
  if (!result.resolvedPathname || !result.invocationTarget) {
    return { kind: "missing", status, headers, requestHeaders };
  }

  const page = aliases.get(result.resolvedPathname) ?? result.resolvedPathname;
  const target = languages.of(page)
    ? result.invocationTarget.pathname
    : languages.withoutDefault(result.invocationTarget.pathname);
  const isUnchanged = languages.withoutDefault(target) === languages.withoutDefault(routed.pathname);
  const language = languages.of(isUnchanged && !(page in app.files) ? url.pathname : target);
  if (language && !languages.of(page)) return { kind: "missing", status, headers, requestHeaders };
  const needsSlash = app.trailingSlash && !target.endsWith("/") && !target.startsWith(`${app.basePath}/_next/`);
  const pathname = isUnchanged ? url.pathname : needsSlash ? `${target}/` : target;
  const query = { ...(isUnchanged ? {} : dynamicParams(app, page, pathname)), ...result.invocationTarget.query };
  if (requestHeaders.get("rsc") === "1")
    tellRouterAboutRewrite(headers, url, isUnchanged ? pathname : result.invocationTarget.pathname, query);
  return {
    kind: "page",
    page,
    url: pathname + search(url, query),
    query,
    params: isUnchanged ? undefined : paramsIn(app, page, query),
    language: languages.of(page),
    status,
    headers,
    requestHeaders,
  };
}

function paramsIn(app: App, page: string, query: ResolveRoutesQuery): Params | undefined {
  const route = app.prerendered[page] ?? page;
  const found = Object.entries(query).filter(([name]) => /^nxt[PI]/.test(name));
  if (found.length === 0) return undefined;
  return Object.fromEntries(
    found.map(([prefixed, value]) => {
      const name = prefixed.slice("nxtP".length);
      const parts = [value ?? ""].flat();
      if (!route.includes(`[...${name}]`)) return [name, decodeURIComponent(parts[0] ?? "")];
      return [name, parts.flatMap((part) => part.split("/")).map(decodeURIComponent)];
    }),
  );
}

function dynamicParams(app: App, page: string, pathname: string): Record<string, string> {
  const rule = app.routes.dynamicRoutes.find((rule) => "source" in rule && rule.source === app.prerendered[page]);
  const path = pathname.slice(app.basePath.length);
  const language = app.i18n ? `/${app.i18n.defaultLocale}` : "";
  const matched = rule && new RegExp(rule.sourceRegex, "i").exec(app.basePath + language + path);
  const params = Object.entries(matched?.groups ?? {}).filter(([name]) => name.startsWith("nxtP"));
  return Object.fromEntries(params.filter(([, value]) => value !== undefined));
}

export function pageUrl({ basePath, buildId, routes }: App, url: URL): URL {
  const asked = new URL(url);
  const data = `${basePath}/_next/data/${buildId}/`;
  if (!routes.shouldNormalizeNextData || !asked.pathname.startsWith(data)) return asked;
  const page = asked.pathname.slice(data.length).replace(/\.json$/, "");
  asked.pathname = `${basePath}/${page === "index" ? "" : page}`;
  return asked;
}

const withoutSlash = (pathname: string) => pathname.replace(/(.)\/$/, "$1");

type Languages = {
  of(pathname: string): string | undefined;
  prefix(pathname: string, hostname: string): string;
  withoutDefault(pathname: string): string;
  aliases(pathname: string): string[];
};

function createLanguages({ i18n, basePath }: App): Languages {
  const defaults = i18n ? [i18n.defaultLocale, ...(i18n.domains ?? []).map((domain) => domain.defaultLocale)] : [];
  const bare = (pathname: string) => pathname.slice(basePath.length);
  const find = (pathname: string) => {
    const path = bare(pathname).replace(/^\/_next\/data\/[^/]+/, "") || "/";
    return i18n && normalizeLocalePath(path.replace(/\.json$/, ""), i18n.locales).detectedLocale;
  };
  const isShared = (pathname: string) => /^\/(_next|api)(\/|$)/.test(bare(pathname));
  const add = (pathname: string, language: string) => `${basePath}/${language}${bare(pathname).replace(/^\/$/, "")}`;
  return {
    of: find,
    prefix(pathname, hostname) {
      if (!i18n || isShared(pathname) || find(pathname)) return pathname;
      return add(pathname, detectDomainLocale(i18n.domains, hostname)?.defaultLocale ?? i18n.defaultLocale);
    },
    withoutDefault(pathname) {
      const language = find(pathname);
      if (!language || !defaults.includes(language)) return pathname;
      return basePath + bare(pathname).slice(language.length + 1) || "/";
    },
    aliases(pathname) {
      const language = find(pathname);
      if (language) return bare(pathname) === `/${language}` ? [`${pathname}/`] : [];
      if (isShared(pathname)) return [];
      return defaults.flatMap((language) => {
        const alias = add(pathname, language);
        return bare(alias) === `/${language}` ? [alias, `${alias}/`] : [alias];
      });
    },
  };
}

function tellRouterAboutRewrite(headers: Headers, url: URL, pathname: string, query: ResolveRoutesQuery): void {
  if (pathname !== url.pathname) headers.set("x-nextjs-rewritten-path", pathname);
  const visible = Object.entries(query).filter(([name]) => name !== "_rsc" && !/^nxt[IP]/.test(name));
  const rewritten = search(url, Object.fromEntries(visible)).slice(1);
  const original = new URLSearchParams(url.search);
  original.delete("_rsc");
  if (rewritten !== original.toString()) headers.set("x-nextjs-rewritten-query", rewritten);
}

function addQuery(target: URL, original: URL): void {
  const own = new Set(target.searchParams.keys());
  const merged = new URLSearchParams();
  for (const [name, value] of original.searchParams) if (!own.has(name)) merged.append(name, value);
  for (const [name, value] of target.searchParams) merged.append(name, value);
  target.search = merged.toString();
}

function relativeTo(url: URL, location: string, query?: URL): string {
  if (!URL.canParse(location, url.href)) return location;
  const target = new URL(location, url);
  if (query && target.search) addQuery(target, query);
  return target.origin === url.origin ? target.pathname + target.search + target.hash : location;
}

function search(original: URL, query: ResolveRoutesQuery): string {
  const params = new URLSearchParams();
  for (const [name, value] of Object.entries(query)) {
    for (const one of Array.isArray(value) ? value : [value]) params.append(name, one);
  }
  if (params.toString() === original.searchParams.toString()) return original.search;
  return params.size > 0 ? `?${params}` : "";
}
