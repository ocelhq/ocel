import { existsSync } from "node:fs";
import { mkdir, readdir, writeFile } from "node:fs/promises";
import { dirname, join, relative, sep } from "node:path";

import { packEntry, pagePath } from "@ocel-internal/nextjs-runtime/cache-entry";

import type { Complete } from "./complete.ts";

type NextCache = { get(key: string, context: { kind: string; isFallback: boolean }): Promise<object | null> };

const maxConcurrentSaves = 32;

export async function savePrerenders(
  { distDir, outputs }: Complete,
  into: string,
  require: NodeJS.Require,
): Promise<void> {
  const { default: FileSystemCache } = require("next/dist/server/lib/incremental-cache/file-system-cache");
  const { nodeFs } = require("next/dist/server/lib/node-fs-methods");
  const serverDir = join(distDir, "server");
  const cache: NextCache = new FileSystemCache({
    fs: nodeFs,
    flushToDisk: true,
    serverDistDir: serverDir,
    revalidatedTags: [],
    maxMemoryCacheSize: 0,
  });

  const files = new Set(outputs.staticFiles.map(({ filePath }) => filePath));
  const pages = (await prerenderedPages(serverDir)).filter(({ html }) => !html || !files.has(html));
  const save = async () => {
    for (let page = pages.pop(); page; page = pages.pop()) {
      const entry = await cache.get(page.key, page);
      if (!entry) throw new Error(`the build has no prerendered ${page.key}`);
      const file = join(into, pagePath(page.key));
      await mkdir(dirname(file), { recursive: true });
      await writeFile(file, packEntry(entry));
    }
  };
  await Promise.all(Array.from({ length: maxConcurrentSaves }, save));
}

type Page = { key: string; kind: string; isFallback: boolean; html?: string };

async function prerenderedPages(serverDir: string): Promise<Page[]> {
  const keptTogether = join(serverDir, "route-cache");
  if (existsSync(keptTogether)) {
    const kinds = await readdir(keptTogether);
    return (await Promise.all(kinds.map((kind) => pagesUnder(serverDir, join("route-cache", kind), kind)))).flat();
  }
  const app = await pagesUnder(join(serverDir, "app"), "", "APP_PAGE");
  return [...app, ...(await pagesUnder(join(serverDir, "pages"), "", "PAGES"))];
}

async function pagesUnder(root: string, dir: string, kind: string): Promise<Page[]> {
  if (!existsSync(join(root, dir))) return [];
  const files = await readdir(join(root, dir), { recursive: true });
  return files.flatMap((file) => {
    const [, name, extension] = /^(.*)\.(html|body)$/.exec(file) ?? [];
    if (!name) return [];
    const key = `/${relative(root, join(root, dir, name))
      .split(sep)
      .join("/")}`;
    if (extension === "body") return { key, kind: "APP_ROUTE", isFallback: false };
    const isFallback = !existsSync(join(root, dir, `${name}${kind === "PAGES" ? ".json" : ".rsc"}`));
    const isStatic = kind === "PAGES" && isFallback && !name.includes("[");
    return isStatic ? [] : { key, kind, isFallback, html: join(root, dir, file) };
  });
}
