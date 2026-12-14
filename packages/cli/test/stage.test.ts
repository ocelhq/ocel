import assert from "node:assert/strict";
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { breakChecksums, fakeRelease, scratch, version } from "../fakerelease.ts";
import { stage } from "../stage.ts";

const skip = process.platform === "win32" && "it runs shell scripts";
const installed = (program?: string) => {
  const modules = join(scratch(), "node_modules");
  const packages = stage(fakeRelease(program).dir, version, modules);
  return { packages, launcher: join(modules, "@ocel/cli/bin/ocel.js") };
};

test("the cli package needs the binary of each platform, at its own version", { skip }, () => {
  const { packages } = installed();
  const cli = packages.at(-1);
  assert.equal(cli?.name, "@ocel/cli");
  const manifest = JSON.parse(readFileSync(join(cli.dir, "package.json"), "utf8"));
  assert.equal(manifest.version, version);
  assert.deepEqual(manifest.optionalDependencies, {
    "@ocel/cli-darwin-arm64": version,
    "@ocel/cli-darwin-x64": version,
    "@ocel/cli-linux-arm64": version,
    "@ocel/cli-linux-x64": version,
    "@ocel/cli-win32-x64": version,
  });
  const linux = packages.find(({ name }) => name === "@ocel/cli-linux-arm64");
  assert.ok(linux);
  const { os, cpu } = JSON.parse(readFileSync(join(linux.dir, "package.json"), "utf8"));
  assert.deepEqual({ os, cpu }, { os: ["linux"], cpu: ["arm64"] });
});

test("the windows package holds ocel.exe", { skip }, () => {
  const windows = installed().packages.find(({ name }) => name === "@ocel/cli-win32-x64");
  assert.ok(windows && existsSync(join(windows.dir, "bin/ocel.exe")));
});

test("the launcher says that npm installed ocel", { skip }, () => {
  const { launcher } = installed('#!/bin/sh\necho "$OCEL_INSTALL_METHOD"\n');
  assert.equal(execFileSync(process.execPath, [launcher], { encoding: "utf8" }), "npm\n");
});

test("the launcher passes on the arguments, the output and the exit code", { skip }, () => {
  const { launcher } = installed('#!/bin/sh\necho "$*"\nexit 7\n');
  const { stdout, status } = spawnSync(process.execPath, [launcher, "deploy", "-p", "aws"], { encoding: "utf8" });
  assert.deepEqual({ stdout, status }, { stdout: "deploy -p aws\n", status: 7 });
});

test("the launcher waits for ocel to stop when it is interrupted", { skip }, async () => {
  const { launcher } = installed(
    "#!/bin/sh\ntrap 'sleep 0.2; echo stopped; exit 130' INT\necho ready\nwhile :; do sleep 0.05; done\n",
  );
  const child = spawn(process.execPath, [launcher], { detached: true, stdio: ["ignore", "pipe", "inherit"] });
  let output = "";
  child.stdout.on("data", (chunk) => {
    output += chunk;
    if (output === "ready\n" && child.pid) process.kill(-child.pid, "SIGINT");
  });
  const status = await new Promise((resolve) => child.on("close", resolve));
  assert.deepEqual({ output, status }, { output: "ready\nstopped\n", status: 130 });
});

test("a binary that doesn't match its checksum is refused", { skip }, () => {
  const { dir } = fakeRelease();
  breakChecksums(dir);
  assert.throws(() => stage(dir, version, scratch()), /doesn't match checksums\.txt/);
});
