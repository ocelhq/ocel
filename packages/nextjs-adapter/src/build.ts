import { existsSync } from "node:fs";
import { readdir, readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { extname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

import type { App, EdgeEntry, Entry, StaticFile } from "@ocel-internal/nextjs-runtime/app";
import { usedEdgeModules, usedImageModules, usedNextModules } from "@ocel-internal/nextjs-runtime/next";

import { assetPath, type Complete, imageConfig, isPagesRouterFile, type Outputs, withServedPaths } from "./complete.ts";
import { type Edge, readEdge } from "./edge.ts";

type Route = Outputs["pages" | "appPages" | "pagesApi" | "appRoutes"][number] | NonNullable<Outputs["middleware"]>;

export type Build = {
  app: App;
  edge: Edge;
  files: string[];
  staticFiles: { file: string; path: string; type: string }[];
  maxDuration?: number;
};

export async function readBuild(given: Complete, require: NodeJS.Require): Promise<Build> {
  const complete = withServedPaths(given, require);
  const { outputs, routing, config, repoRoot, projectDir, distDir } = complete;
  const fromRoot = (file: string) => relative(repoRoot, file).split(sep).join("/");
  const routes = [...outputs.pages, ...outputs.pagesApi, ...outputs.appPages, ...outputs.appRoutes];
  const edgeAssets = await edgeAssetNames(distDir);

  const entries: App["entries"] = {};
  const pages: App["pages"] = {};
  for (const route of routes) {
    if (isInternal(route.pathname)) continue;
    const entry = toEntry(route, edgeAssets, fromRoot);
    const name = entry.runtime === "edge" ? entry.key : entry.file;
    entries[name] ??= entry;
    pages[route.pathname] = name;
  }
  const prerendered: App["prerendered"] = {};
  for (const prerender of outputs.prerenders) {
    if (isInternal(prerender.pathname)) continue;
    const parent = routes.find((route) => route.id === prerender.parentOutputId);
    const name = parent && pages[parent.pathname];
    if (!name) continue;
    pages[prerender.pathname] = name;
    if (parent.type !== "APP_ROUTE") prerendered[prerender.pathname] = parent.pathname.slice(config.basePath.length);
  }

  const typeOf = contentTypes(require);
  const staticFiles: Build["staticFiles"] = [];
  const files: App["files"] = {};
  const emptyData: App["emptyData"] = {};
  for (const output of outputs.staticFiles) {
    const file = await toStaticFile(output, distDir, typeOf);
    files[output.pathname] = file;
    if (file.page && routing.shouldNormalizeNextData) {
      const page = output.pathname.slice(config.basePath.length) || "/";
      const name = page === "/" ? "/index" : page.replace(/^\/index(?=\/|$)/, "/index/index");
      emptyData[`${config.basePath}/_next/data/${complete.buildId}${name}.json`] = page;
    }
    staticFiles.push({ file: output.filePath, path: file.path, type: file.type });
  }
  for (const file of await filesUnder(join(projectDir, "public"))) {
    const name = relative(join(projectDir, "public"), file).split(sep).join("/");
    const path = `${config.basePath}/${name}`.slice(1);
    files[`/${encodeURI(path)}`] = { path, type: typeOf(file), cacheControl: "public, max-age=0" };
    staticFiles.push({ file, path, type: typeOf(file) });
  }

  const images = imageConfig(config);
  const functions = [...routes, ...(outputs.middleware ? [outputs.middleware] : [])];
  const durations = functions.flatMap(({ config }) => config.maxDuration ?? []);
  const matchers = outputs.middleware?.config.matchers?.map(withOptionalLanguage) ?? [];
  const { middlewareMatchers: _matchers, rsc: _rsc, ...rules } = routing;
  return {
    app: {
      root: relative(join(distDir, "ocel"), repoRoot).split(sep).join("/"),
      projectDir: fromRoot(projectDir),
      buildId: complete.buildId,
      deploymentId: config.deploymentId ?? "",
      basePath: config.basePath,
      assetPath: assetPath(config),
      trailingSlash: config.trailingSlash,
      skipProxyUrlNormalize: config.skipProxyUrlNormalize ?? false,
      compress: config.compress,
      i18n: (config.i18n ?? undefined) as App["i18n"],
      bodySizeLimit: bytes(config.experimental.proxyClientMaxBodySize),
      externalRewriteTimeout: config.experimental.proxyTimeout,
      routes: {
        ...rules,
        dynamicRoutes: config.i18n ? rules.dynamicRoutes.map(withoutApiLanguage) : rules.dynamicRoutes,
        middlewareMatchers: matchers,
      },
      entries,
      pages,
      prerendered,
      files,
      emptyData,
      images,
      proxy: outputs.middleware && toEntry(outputs.middleware, edgeAssets, fromRoot),
    },
    edge: readEdge(complete, matchers, files),
    files: await functionFiles(complete, functions, images !== undefined, require),
    staticFiles,
    maxDuration: durations.length > 0 ? Math.max(...durations) : undefined,
  };
}

const languageSegment = "(?:\\/((?!_next\\/)[^/.]{1,}))";
const withOptionalLanguage = (
  matcher: NonNullable<NonNullable<Outputs["middleware"]>["config"]["matchers"]>[number],
) => ({
  ...matcher,
  sourceRegex: matcher.sourceRegex.replace(languageSegment, `${languageSegment}?`),
});

const withoutApiLanguage = (rule: Complete["routing"]["dynamicRoutes"][number]) =>
  rule.source?.startsWith("/api/")
    ? {
        ...rule,
        sourceRegex: rule.sourceRegex.replace("[/]?(?<nextLocale>[^/]{1,})", ""),
        destination: rule.destination
          ?.replace("/$nextLocale", "")
          .replace(/\$(\d+)/g, (_, group) => `$${Number(group) - 1}`),
      }
    : rule;

const isInternal = (pathname: string) => /\.rsc$/.test(pathname);
const bytes = (size: unknown) => (typeof size === "number" ? size : undefined);

function toEntry(route: Route, edgeAssets: Set<string>, fromRoot: (file: string) => string): Entry {
  if (!route.edgeRuntime) return { runtime: "nodejs", file: fromRoot(route.filePath) };
  const entry: EdgeEntry = {
    runtime: "edge",
    key: route.edgeRuntime.entryKey,
    handler: route.edgeRuntime.handlerExport,
    scripts: [],
    assets: {},
    wasm: mapValues(route.wasmAssets ?? {}, fromRoot),
    env: route.config.env ?? {},
  };
  for (const [name, file] of Object.entries(route.assets)) {
    if (edgeAssets.has(name)) entry.assets[name] = fromRoot(file);
    else if (extname(name) === ".js") entry.scripts.push(fromRoot(file));
  }
  return entry;
}

async function edgeAssetNames(distDir: string): Promise<Set<string>> {
  type Function = { assets?: { name: string }[] };
  const manifest: { middleware: Record<string, Function>; functions: Record<string, Function> } = JSON.parse(
    await readFile(join(distDir, "server", "middleware-manifest.json"), "utf8"),
  );
  const functions = [...Object.values(manifest.middleware), ...Object.values(manifest.functions)];
  return new Set(functions.flatMap(({ assets = [] }) => assets.map(({ name }) => name)));
}

async function toStaticFile(
  output: Outputs["staticFiles"][number],
  distDir: string,
  typeOf: (file: string) => string,
): Promise<StaticFile> {
  const cacheControl = "public, max-age=0, must-revalidate";
  if (isPagesRouterFile(output, distDir)) {
    const path = relative(join(distDir, "server"), output.filePath).split(sep).join("/");
    return { path: `_next/${path}`, type: "text/html; charset=utf-8", cacheControl, page: true };
  }
  const path = decodeURI(output.pathname).slice(1);
  if (extname(output.filePath) !== ".body") {
    const isBundled = output.filePath.startsWith(join(distDir, "static") + sep);
    const kept = isBundled ? "public, max-age=31536000, immutable" : cacheControl;
    return { path, type: typeOf(output.filePath), cacheControl: kept };
  }
  const { headers }: { headers: Record<string, string> } = JSON.parse(
    await readFile(output.filePath.replace(/\.body$/, ".meta"), "utf8"),
  );
  return {
    path,
    type: headers["content-type"] ?? typeOf(output.pathname),
    cacheControl: headers["cache-control"] ?? cacheControl,
  };
}

async function filesUnder(dir: string): Promise<string[]> {
  if (!existsSync(dir)) return [];
  const found = await readdir(dir, { recursive: true, withFileTypes: true });
  return found.filter((entry) => !entry.isDirectory()).map((entry) => join(entry.parentPath, entry.name));
}

function contentTypes(require: NodeJS.Require): (file: string) => string {
  const { getContentType } = require("next/dist/server/serve-static") as {
    getContentType(extension: string): string | null;
  };
  return (file) => {
    const type = getContentType(extname(file).slice(1)) ?? "application/octet-stream";
    return /^text\/|^application\/(javascript|json)/.test(type) ? `${type}; charset=UTF-8` : type;
  };
}

async function functionFiles(
  complete: Complete,
  functions: Route[],
  optimizesImages: boolean,
  require: NodeJS.Require,
): Promise<string[]> {
  const files = new Set<string>();
  for (const route of functions) {
    files.add(route.filePath);
    for (const file of Object.values(route.assets)) files.add(file);
    for (const file of Object.values(route.wasmAssets ?? {})) files.add(file);
  }
  for (const file of await traceModules(complete, functions, optimizesImages, require)) files.add(file);
  return [...files].sort();
}

async function traceModules(
  { repoRoot, projectDir, config }: Complete,
  functions: Route[],
  optimizesImages: boolean,
  require: NodeJS.Require,
): Promise<string[]> {
  const { nodeFileTrace } = require("next/dist/compiled/@vercel/nft") as typeof import("@vercel/nft");
  const used = [
    ...usedNextModules,
    ...(functions.some((route) => route.edgeRuntime) ? usedEdgeModules : []),
    ...(optimizesImages ? usedImageModules : []),
  ];
  const modules = used.map((name) => require.resolve(name));
  const ownCache = Object.values(config.cacheHandlers ?? {}).flatMap((path) =>
    path ? require.resolve(resolve(projectDir, path.startsWith("file:") ? fileURLToPath(path) : path)) : [],
  );
  const { fileList } = await nodeFileTrace([...modules, ...ownCache], {
    base: repoRoot,
    ignore: optimizesImages ? ["**/node_modules/sharp", "**/node_modules/sharp/**"] : [],
  });
  const files = [...fileList].map((file) => resolve(repoRoot, file));
  if (optimizesImages) files.push(createRequire(require.resolve("next/package.json")).resolve("sharp"));
  return files;
}

const mapValues = (record: Record<string, string>, change: (value: string) => string) =>
  Object.fromEntries(Object.entries(record).map(([name, value]) => [name, change(value)]));
