import type { Stats } from "node:fs";
import { readFile, stat } from "node:fs/promises";
import { resolve, sep } from "node:path";
import { json } from "node:stream/consumers";

import { type NodeFileTraceOptions, nodeFileTrace } from "@vercel/nft";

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
let appRootTraced = false;

const ignore = (relative: string) => {
  const path = resolve(base, relative);
  if (path === appGlob) appRootTraced = true;
  if (isIgnored(path) || isPrivate(relative)) return true;
  if (path.includes(`${sep}node_modules${sep}`)) return false;
  return isPublic(path) || isEnvFile(path);
};

const options: NodeFileTraceOptions = { base, processCwd: appDir, ignore };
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
process.stdout.write(JSON.stringify({ files, appRootTraced }));
