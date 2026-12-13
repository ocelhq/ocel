import { resolve, sep } from "node:path";
import { json } from "node:stream/consumers";

import { nodeFileTrace } from "@vercel/nft";

const { base, appDir, file, compiled } = await json(process.stdin);
const under = (dir) => (path) => path === dir || path.startsWith(dir + sep);

const isPublic = under(resolve(appDir, "public"));
const isOwnOutput = under(resolve(appDir, ".ocel"));
const isEnvFile = (path) => /[\\/]\.env(\.[^\\/]*)?$/.test(path);

const ignore = (relative) => {
  const path = resolve(base, relative);
  if (isOwnOutput(path)) return true;
  if (path.includes(`${sep}node_modules${sep}`)) return false;
  return isPublic(path) || isEnvFile(path);
};

const options = { base, processCwd: appDir, ignore };
if (compiled !== undefined) {
  const { readFile, stat } = await import("node:fs/promises");
  const source = Buffer.from(compiled, "base64").toString();
  options.readFile = (path) => (path === file ? source : readFile(path).catch(() => null));
  options.stat = (path) =>
    path === file
      ? { isFile: () => true, isDirectory: () => false, isSymbolicLink: () => false }
      : stat(path).catch(() => null);
}

const { fileList } = await nodeFileTrace([file], options);
process.stdout.write(JSON.stringify([...fileList].map((path) => resolve(base, path)).sort()));
