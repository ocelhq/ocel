import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { chmodSync, existsSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { pathToFileURL } from "node:url";

import { breakChecksums, fakeRelease, scratch, version } from "../fakerelease.ts";

const skip = process.platform === "win32" && "it runs shell scripts";
const script = join(import.meta.dirname, "../../../www/public/install.sh");

const install = (releases: string, { home = scratch(), path = "" } = {}) => {
  const { stdout, stderr, status } = spawnSync("sh", [script], {
    encoding: "utf8",
    env: {
      HOME: home,
      PATH: `${path}:/usr/bin:/bin`,
      OCEL_RELEASES: pathToFileURL(releases).href,
      OCEL_VERSION: `v${version}`,
    },
  });
  return { stdout, stderr, status, binary: join(home, ".local/bin/ocel") };
};

test("install.sh installs an ocel that runs, and says how to reach it", { skip }, () => {
  const { stdout, stderr, status, binary } = install(fakeRelease().releases);
  assert.equal(status, 0, stderr);
  assert.equal(execFileSync(binary, ["--version"], { encoding: "utf8" }), `ocel ${version} --version\n`);
  assert.match(stdout, /export PATH=/);
});

test("install.sh replaces the ocel it installed before", { skip }, () => {
  const home = scratch();
  const path = join(home, ".local/bin");
  install(fakeRelease("#!/bin/sh\necho old\n").releases, { home });
  const { stdout, binary } = install(fakeRelease("#!/bin/sh\necho new\n").releases, { home, path });
  assert.equal(execFileSync(binary, { encoding: "utf8" }), "new\n");
  assert.equal(stdout, `Installed ocel ${version} in ${path}\n`);
});

test("install.sh names another ocel that the shell finds first", { skip }, () => {
  const other = scratch();
  mkdirSync(other, { recursive: true });
  writeFileSync(join(other, "ocel"), "#!/bin/sh\n");
  chmodSync(join(other, "ocel"), 0o755);
  const { stdout } = install(fakeRelease().releases, { path: other });
  assert.match(stdout, new RegExp(`another ocel first: ${other}/ocel`));
});

test("install.sh installs nothing when the checksum is wrong", { skip }, () => {
  const { releases, dir } = fakeRelease();
  breakChecksums(dir);
  const { status, stderr, binary } = install(releases);
  assert.equal(status, 1);
  assert.match(stderr, /doesn't match checksums\.txt/);
  assert.equal(existsSync(binary), false);
});
