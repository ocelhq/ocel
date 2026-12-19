import type { Stats } from "node:fs";
import { readFile, stat } from "node:fs/promises";
import { relative, resolve, sep } from "node:path";
import { json } from "node:stream/consumers";

import { type NodeFileTraceOptions, nodeFileTrace, resolve as resolveDependency } from "@vercel/nft";

type Request = {
  base: string;
  appDir: string;
  ignored: string;
  file: string;
  compiled?: string;
  privateName: string;
  external?: string[];
};

const { base, appDir, ignored, file, compiled, privateName, external = [] } = (await json(process.stdin)) as Request;
const isInside = (dir: string) => (path: string) => path === dir || path.startsWith(dir + sep);

const isPublic = isInside(resolve(appDir, "public"));
const isIgnored = isInside(ignored);
const privateFileName = new RegExp(privateName, "i");
const isPrivate = (relative: string) => relative.split(sep).some((name) => privateFileName.test(name));

const appGlob = resolve(appDir, "**", "*");
const toolingConfig = /^(eslint|prettier|jest|vitest)\.config\.[cm]?[jt]s$/;
let appRootTraced = false;

const excluded = external.map((name) => `${sep}node_modules${sep}${name.replaceAll("/", sep)}${sep}`);
const externalRoots = new Set<string>();
const ignore = (name: string) => {
  const path = resolve(base, name);
  if (path === appGlob) appRootTraced = true;
  if (isIgnored(path) || isPrivate(name)) return true;
  if (path.includes(`${sep}node_modules${sep}`)) {
    for (const prefix of excluded) {
      const start = (path + sep).indexOf(prefix);
      if (start < 0) continue;
      if (compiled === undefined) externalRoots.add(path.slice(0, start + prefix.length - 1));
      return true;
    }
    return false;
  }
  if (appRootTraced && toolingConfig.test(relative(appDir, path))) return true;
  return isPublic(path);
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
  options.mixedModules = true;
  const source = Buffer.from(compiled, "base64")
    .toString()
    .replaceAll("__toESM(require(", "__importStar(require(")
    .replaceAll("__require.resolve(", "require.resolve(");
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
const files = [...paths.map((path) => resolve(base, path)), ...externalRoots].sort();
process.stdout.write(JSON.stringify({ files, appRootTraced, validate }));
