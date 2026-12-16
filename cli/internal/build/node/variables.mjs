import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { parseEnv } from "node:util";

const [, path, framework] = process.argv;
const contents = readFileSync(path, "utf8");

const readAsNextjs = () => {
  for (const name of Object.keys(process.env)) delete process.env[name];
  const dir = process.cwd();
  const next = createRequire(join(dir, "package.json")).resolve("next/package.json");
  const { processEnv } = createRequire(next)("@next/env");
  return processEnv([{ path, contents, env: {} }], dir, console, true)[1];
};

console.log(JSON.stringify(framework === "nextjs" ? readAsNextjs() : parseEnv(contents)));
