#!/usr/bin/env node
import { spawn, spawnSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { cpSync, existsSync, mkdtempSync, openSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer, connect } from "node:net";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { setTimeout as wait } from "node:timers/promises";

import { appDir, buildLog, serverLog, writeState } from "./app.mjs";

const typescript = "^5";
const harnessTest = /\.(test|spec)\.[cm]?[jt]sx?$/;
const skippedDirs = new Set(["node_modules", ".next", ".ocel", ".git"]);
const deploymentId = `dpl_${randomBytes(8).toString("hex")}`;
const hasTypeScriptConfig = ["next.config.ts", "next.config.mts"].some((name) => existsSync(join(appDir, name)));
const env = {
  ...process.env,
  NEXT_PRIVATE_TEST_MODE: "e2e",
  NEXT_DEPLOYMENT_ID: deploymentId,
  ...(hasTypeScriptConfig ? { __NEXT_NODE_NATIVE_TS_LOADER_ENABLED: "true" } : {}),
};

const run = (command, args) => {
  const log = openSync(buildLog, "a");
  const { status, signal, error } = spawnSync(command, args, { cwd: appDir, env, stdio: ["ignore", log, log] });
  if (status === 0) return;
  console.error(readFileSync(buildLog, "utf8").split("\n").slice(-100).join("\n"));
  throw new Error(`${command} ${args.join(" ")} failed: ${error?.message ?? signal ?? status}`);
};

const dropHarnessTests = (dir) => {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory() && !skippedDirs.has(entry.name)) dropHarnessTests(path);
    else if (entry.isFile() && harnessTest.test(entry.name)) rmSync(path);
  }
};

const preparePackage = () => {
  const path = join(appDir, "package.json");
  const pkg = JSON.parse(readFileSync(path, "utf8"));
  pkg.scripts = { build: "next build", ...pkg.scripts };
  if (pkg.packageManager?.startsWith("npm@")) {
    pkg.scripts.build = pkg.scripts.build.replace("pnpm post-build", "npm run post-build");
  }
  if (pkg.dependencies?.typescript) pkg.dependencies.typescript = typescript;
  else pkg.devDependencies = { ...pkg.devDependencies, typescript };
  pkg.overrides = { ...pkg.overrides, typescript };
  pkg.pnpm = { ...pkg.pnpm, overrides: { ...pkg.pnpm?.overrides, typescript } };
  writeFileSync(path, JSON.stringify(pkg, null, 2));
  return pkg;
};

const install = (pkg) => {
  if (existsSync(join(appDir, "node_modules", ".bin", "next"))) return;
  if (pkg.packageManager?.startsWith("npm@")) run("npm", ["install", "--no-audit", "--no-fund", "--prefer-offline"]);
  else run("pnpm", ["install", "--prefer-offline", "--no-frozen-lockfile"]);
};

const unusedPort = () =>
  new Promise((resolve, reject) => {
    const server = createServer().on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address();
      server.close(() => resolve(port));
    });
  });

const listens = (port) =>
  new Promise((resolve) => {
    const socket = connect(port, "127.0.0.1");
    socket.on("connect", () => resolve(socket.destroy() && true)).on("error", () => resolve(false));
  });

const hostPackages = ["node_modules", "node_modules/.pnpm/node_modules"].map((dir) => join(appDir, dir)).join(delimiter);

const serve = async (output) => {
  const root = mkdtempSync(join(tmpdir(), "ocel-nextjs-"));
  cpSync(join(output, "functions", "index.func"), join(root, "function"), { recursive: true, verbatimSymlinks: true });
  for (const dir of ["static", "cache"]) {
    if (existsSync(join(output, dir))) cpSync(join(output, dir), join(root, "storage", "release", dir), { recursive: true });
  }
  const port = await unusedPort();
  const log = openSync(serverLog, "a");
  const server = spawn(process.execPath, [join(root, "function", "run.mjs")], {
    cwd: root,
    env: { ...env, NODE_PATH: hostPackages, NODE_ENV: "production", ADDRESS: `127.0.0.1:${port}`, OCEL_STORAGE_DIR: join(root, "storage") },
    stdio: ["ignore", log, log],
    detached: true,
  });
  server.unref();
  writeState({ pid: server.pid, root, deploymentId });
  for (let attempt = 0; attempt < 200; attempt++) {
    if (await listens(port)) return `http://localhost:${port}`;
    await wait(50);
  }
  throw new Error(`the function never listened: ${readFileSync(serverLog, "utf8")}`);
};

dropHarnessTests(appDir);
install(preparePackage());
const output = join(appDir, ".ocel", "output");
run(process.env.OCEL_BUILD_NEXTJS, [appDir, output]);
console.log(await serve(output));
process.exit(0);
