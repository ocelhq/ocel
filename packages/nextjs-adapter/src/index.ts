import { mkdirSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join, relative, sep } from "node:path";
import process from "node:process";

import type { NextAdapter } from "next";

import { readBuild } from "./build.ts";
import { savePrerenders } from "./prerenders.ts";
import { type Refusal, refuseConfig, refuseOutputs } from "./refusals.ts";

const productionBuild = "phase-production-build";

const folder = (name: "OCEL_NEXTJS_BUILD_DIR" | "OCEL_NEXTJS_CACHE_DIR") => {
  const dir = process.env[name];
  if (!dir) throw new Error(`${name} is not set`);
  return dir;
};

const write = (name: string, value: unknown) => {
  const dir = folder("OCEL_NEXTJS_BUILD_DIR");
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, name), JSON.stringify(value));
};

const refuse = (refusal: Refusal | undefined) => {
  if (!refusal) return;
  write("refusal.json", refusal);
  throw new Error(refusal.message);
};

const adapter: NextAdapter = {
  name: "ocel",

  modifyConfig(config, { phase }) {
    if (phase !== productionBuild) return config;
    refuse(refuseConfig(config));
    const deploymentId = process.env.NEXT_DEPLOYMENT_ID || config.deploymentId;
    return { ...config, deploymentId, experimental: { ...config.experimental, trustHostHeader: true } };
  },

  async onBuildComplete(complete) {
    refuse(refuseOutputs(complete.outputs));
    const require = createRequire(join(complete.projectDir, "package.json"));
    const { app, edge, files, staticFiles, maxDuration } = await readBuild(complete, require);
    await savePrerenders(complete.distDir, folder("OCEL_NEXTJS_CACHE_DIR"), require);
    write("app.json", app);
    write("build.json", {
      root: complete.repoRoot,
      runtimeDir: relative(complete.repoRoot, join(complete.distDir, "ocel")).split(sep).join("/"),
      edge,
      files,
      staticFiles,
      maxDuration,
    });
  },
};

export default adapter;
