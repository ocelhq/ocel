import { type App, imagePath } from "@ocel-internal/nextjs-runtime/app";

import { assetPath, type Complete, imageConfig } from "./complete.ts";

type Condition = { type: string; key?: string; value?: string };
type Conditions = { has?: Condition[]; missing?: Condition[] };
type Rule = Conditions & { path: string };

export type Edge = {
  immutable: string[];
  shared: string[];
  never: Rule[];
  varyBy: string[];
  alsoVary: { path: string; query: string[]; accept: string[] }[];
  privateCookies: string[];
  release: { header: string; query: string };
};

type Matcher = Conditions & { sourceRegex: string };

const revalidateHeader = "x-prerender-revalidate";

export function readEdge({ outputs, routing, config }: Complete, matchers: Matcher[], files: App["files"]): Edge {
  const { basePath, i18n } = config;
  const bundled = `${basePath}/_next/static/`;
  const changesBundled = [...matchers, ...routing.beforeMiddleware, ...routing.beforeFiles].some(({ sourceRegex }) => {
    const rule = new RegExp(sourceRegex, "i");
    return Object.keys(files).some((file) => file.startsWith(bundled) && rule.test(file));
  });
  const shared = new Set<string>();
  for (const [path, { page }] of Object.entries(files)) {
    if (path.startsWith(bundled)) changesBundled && shared.add(`${bundled}**`);
    else if (!path.endsWith(".rsc")) shared.add(page ? path : topLevelPattern(decodeURI(path), basePath));
  }

  const routes = [...outputs.pages, ...outputs.appPages, ...outputs.appRoutes];
  for (const { parentOutputId } of outputs.prerenders) {
    const route = routes.find(({ id }) => id === parentOutputId);
    if (!route || /\.rsc$|\/_not-found$|\/\(\.+\)/.test(route.pathname)) continue;
    const path = route.pathname.slice(basePath.length).replace(/^\/_next\/data\/[^/]+(.*)\.json$/, "$1");
    for (const page of i18n ? [path, `/*${path}`] : [path]) {
      for (const pattern of patternsOf(page)) shared.add(basePath + pattern || "/");
      if (route.type !== "PAGES") continue;
      for (const pattern of patternsOf(page)) shared.add(`${basePath}/_next/data/*${dataPath(pattern)}`);
    }
  }

  if (assetPath(config) !== basePath) shared.add(`${assetPath(config)}/_next/static/**`);
  const images = imageConfig(config);
  if (images) shared.add(basePath + imagePath);

  const conditional = [routing.beforeMiddleware, routing.beforeFiles, routing.afterFiles, routing.fallback]
    .flat()
    .filter(({ has, missing }) => has?.length || missing?.length);
  return {
    immutable: changesBundled ? [] : [bundled],
    shared: [...shared].sort(),
    never: [...matchers, ...conditional, ...(i18n ? [homePageMatcher(basePath)] : [])].map(toRule),
    varyBy: ["rsc", "next-router-prefetch", "next-router-segment-prefetch"],
    alsoVary: images
      ? [{ path: basePath + imagePath, query: ["url", "w", "q"], accept: [...images.images.formats] }]
      : [],
    privateCookies: ["__prerender_bypass", "__next_preview_data"],
    release: { header: "x-deployment-id", query: "dpl" },
  };
}

const homePageMatcher = (basePath: string): Matcher => ({ sourceRegex: `^${basePath}/?$` });

function toRule({ sourceRegex, has, missing }: Matcher): Rule {
  const others = missing?.filter(({ key }) => key !== revalidateHeader);
  return { path: sourceRegex, ...(has?.length ? { has } : {}), ...(others?.length ? { missing: others } : {}) };
}

function topLevelPattern(file: string, basePath: string): string {
  const [first = "", ...rest] = file.slice(basePath.length + 1).split("/");
  return `${basePath}/${first}${rest.length > 0 ? "/**" : ""}`;
}

function patternsOf(path: string): string[] {
  const optional = /^(.*)\/\[\[\.\.\.[^/]+\]\]$/.exec(path)?.[1];
  if (optional !== undefined) return [...patternsOf(optional), `${patternsOf(optional)[0]}/**`];
  const pattern = path
    .split("/")
    .map((segment) => (segment.startsWith("[...") ? "**" : segment.startsWith("[") ? "*" : segment))
    .join("/");
  return [pattern === "/" ? "" : pattern];
}

const dataPath = (pattern: string) => (pattern.endsWith("*") ? pattern : `${pattern || "/index"}.json`);
