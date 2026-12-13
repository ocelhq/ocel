import { mkdirSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join, relative, sep } from "node:path";
import process from "node:process";

import type { NextAdapter } from "next";

import { readBuild } from "./build.ts";
import { type Refusal, refuseConfig, refuseOutputs } from "./refusals.ts";

const productionBuild = "phase-production-build";

const write = (name: string, value: unknown) => {
  const dir = process.env.OCEL_NEXTJS_BUILD_DIR;
  if (!dir) throw new Error("OCEL_NEXTJS_BUILD_DIR is not set");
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
    return { ...config, experimental: { ...config.experimental, trustHostHeader: true } };
  },

  async onBuildComplete(complete) {
    refuse(refuseOutputs(complete.outputs));
    const require = createRequire(join(complete.projectDir, "package.json"));
    const { app, files, staticFiles, maxDuration } = await readBuild(complete, require);
    write("app.json", app);
    write("build.json", {
      root: complete.repoRoot,
      runtimeDir: relative(complete.repoRoot, join(complete.distDir, "ocel")).split(sep).join("/"),
      files,
      staticFiles,
      maxDuration,
    });
  },
};

export default adapter;
