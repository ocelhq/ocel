import type { Stats } from "node:fs";
import { readFile, stat } from "node:fs/promises";
import { relative, resolve, sep } from "node:path";
import { json } from "node:stream/consumers";

import { type NodeFileTraceOptions, nodeFileTrace, resolve as resolveDependency } from "@vercel/nft";

type Request = { base: string; appDir: string; ignored: string; file: string; compiled?: string };

const { base, appDir, ignored, file, compiled } = (await json(process.stdin)) as Request;
const isInside = (dir: string) => (path: string) => path === dir || path.startsWith(dir + sep);

const isPublic = isInside(resolve(appDir, "public"));
const isIgnored = isInside(ignored);
const isEnvFile = (path: string) => /[\\/]\.env(\.[^\\/]*)?$/.test(path);
const privateNames = new Set([
  ".git",
  ".hg",
  ".svn",
  ".git-credentials",
  ".netrc",
  "_netrc",
  ".npmrc",
  ".pnpmrc",
  "bunfig.toml",
  ".bunfig.toml",
]);
const isPrivate = (relative: string) =>
  relative
    .toLowerCase()
    .split(sep)
    .some((name) => privateNames.has(name) || name.startsWith(".yarnrc"));

const appGlob = resolve(appDir, "**", "*");
const toolingConfig = /^(eslint|prettier|jest|vitest)\.config\.[cm]?[jt]s$/;
let appRootTraced = false;

const ignore = (name: string) => {
  const path = resolve(base, name);
  if (path === appGlob) appRootTraced = true;
  if (isIgnored(path) || isPrivate(name)) return true;
  if (path.includes(`${sep}node_modules${sep}`)) return compiled !== undefined;
  if (appRootTraced && toolingConfig.test(relative(appDir, path))) return true;
  return isPublic(path) || isEnvFile(path);
};

let validate = false;
const options: NodeFileTraceOptions = {
  base,
  processCwd: appDir,
  ignore,
  async resolve(id, parent, job, cjs) {
    try {
      return await resolveDependency(id, parent, job, cjs);
    } catch (error) {
      if (compiled === undefined && !parent.includes(`${sep}node_modules${sep}`)) validate = true;
      throw error;
    }
  },
};
if (compiled !== undefined) {
  const source = Buffer.from(compiled, "base64").toString();
  const compiledStats = { isFile: () => true, isDirectory: () => false, isSymbolicLink: () => false } as Stats;
  options.readFile = async (path) => (path === file ? source : readFile(path).catch(() => null));
  options.stat = async (path) => (path === file ? compiledStats : stat(path).catch(() => null));
}

const { fileList } = await nodeFileTrace([file], options);
const paths = [...fileList];
const privateFile = paths.find(isPrivate);
if (privateFile) {
  console.error(`Cannot deploy private file ${privateFile}. Choose a different entrypoint.`);
  process.exit(1);
}
const files = paths.map((path) => resolve(base, path)).sort();
process.stdout.write(JSON.stringify({ files, appRootTraced, validate }));
