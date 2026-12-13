import type { ResolveRoutesParams } from "@next/routing";
import type { NextConfigComplete, NextConfigRuntime } from "next/dist/server/config-shared.js";
import type { ImageConfigComplete } from "next/dist/shared/lib/image-config.js";

export const imagePath = "/_next/image";

export type App = {
  root: string;
  projectDir: string;
  buildId: string;
  deploymentId: string;
  basePath: string;
  assetPath: string;
  trailingSlash: boolean;
  skipProxyUrlNormalize: boolean;
  compress: boolean;
  i18n?: ResolveRoutesParams["i18n"];
  bodySizeLimit?: number;
  externalRewriteTimeout?: number;
  routes: ResolveRoutesParams["routes"];
  entries: Record<string, Entry>;
  pages: Record<string, string>;
  prerendered: Record<string, string>;
  files: Record<string, StaticFile>;
  emptyData: Record<string, string>;
  proxy?: Entry;
  images?: ImageConfig;
};

export type ImageConfig = Pick<NextConfigRuntime, "basePath"> & {
  images: ImageConfigComplete;
  experimental: NextConfigComplete["experimental"];
};

export type Entry = NodeEntry | EdgeEntry;

export type NodeEntry = { runtime: "nodejs"; file: string };

export type EdgeEntry = {
  runtime: "edge";
  key: string;
  handler: string;
  scripts: string[];
  assets: Record<string, string>;
  wasm: Record<string, string>;
  env: Record<string, string>;
};

export type StaticFile = { path: string; type: string; cacheControl: string; page?: true };
