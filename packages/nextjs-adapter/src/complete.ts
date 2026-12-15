import { existsSync } from "node:fs";
import { basename, dirname, join, sep } from "node:path";

import type { App } from "@ocel-internal/nextjs-runtime/app";
import type { NextAdapter } from "next";

export type Complete = Parameters<NonNullable<NextAdapter["onBuildComplete"]>>[0];
export type Outputs = Complete["outputs"];

export function withServedPaths(complete: Complete, require: NodeJS.Require): Complete {
  const { denormalizePagePath } = require("next/dist/shared/lib/page-path/denormalize-page-path") as {
    denormalizePagePath(page: string): string;
  };
  const { outputs, config, distDir } = complete;
  const serve = <Output extends { pathname: string; runtime?: string }>(output: Output): Output => {
    const page = denormalizePagePath(output.pathname.slice(config.basePath.length) || "/");
    const path = output.runtime === "edge" ? page.replace(/\/index$/, "") : page;
    return { ...output, pathname: config.basePath + (path === "/" ? "" : path) || "/" };
  };
  return {
    ...complete,
    outputs: {
      ...outputs,
      pages: outputs.pages.map(serve),
      pagesApi: outputs.pagesApi.map(serve),
      staticFiles: outputs.staticFiles
        .map((file) => ({ ...file, pathname: file.pathname.replaceAll("\\", "/").replace(/\/{2,}/g, "/") }))
        .map((file) =>
          isPagesRouterFile(file, distDir) ? serve({ ...file, filePath: written(file.filePath) }) : file,
        ),
    },
  };
}

const written = (filePath: string) =>
  existsSync(filePath) ? filePath : join(dirname(filePath), "index", basename(filePath));

export const assetPath = ({ basePath, assetPrefix }: Complete["config"]): string =>
  assetPrefix?.startsWith("/") ? assetPrefix : basePath;

export function imageConfig({ basePath, images, experimental }: Complete["config"]): App["images"] {
  if (images.loader !== "default" || images.unoptimized) return undefined;
  const options = Object.entries(experimental).filter(([name]) => name.startsWith("imgOpt"));
  return { basePath, images, experimental: Object.fromEntries(options) } as App["images"];
}

export const isPagesRouterFile = ({ filePath }: { filePath: string }, distDir: string) =>
  filePath.startsWith(join(distDir, "server", "pages") + sep);
