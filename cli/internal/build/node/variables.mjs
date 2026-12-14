import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { parseEnv } from "node:util";

const { dir, deployed, local, nextjs } = JSON.parse(readFileSync(0, "utf8"));

for (const name of Object.keys(process.env)) delete process.env[name];

const read = (files) =>
  (files ?? []).map((path) => ({ path, contents: readFileSync(join(dir, path), "utf8"), env: {} }));

const readAsNode = (files) => Object.assign({}, ...read(files).map(({ contents }) => parseEnv(contents)));

const readAsNextjs = (files) => {
  const next = createRequire(join(dir, "package.json")).resolve("next/package.json");
  const { processEnv } = createRequire(next)("@next/env");
  return processEnv(read(files).reverse(), dir, console, true)[1];
};

const variables = (files) => (nextjs ? readAsNextjs(files) : readAsNode(files));

console.log(JSON.stringify({ deployed: variables(deployed), local: Object.keys(readAsNode(local)) }));
