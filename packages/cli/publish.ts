import { execFileSync, spawnSync } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { parseArgs } from "node:util";

import { type Package, stage } from "./stage.ts";

const { positionals, values } = parseArgs({ allowPositionals: true, options: { "dry-run": { type: "boolean" } } });
const [release, version] = positionals;
if (!release || !version)
  throw new Error("usage: node packages/cli/publish.ts <release directory> <version> [--dry-run]");

const tag = version.includes("-") ? "next" : "latest";

function isPublished({ name, version }: Package) {
  const { status, stdout, stderr } = spawnSync("npm", ["view", `${name}@${version}`, "version", "--json"], {
    cwd: tmpdir(),
    encoding: "utf8",
  });
  if (status === 0) return stdout.trim() !== "";
  if (stdout.includes("E404")) return false;
  throw new Error(`can't look up ${name}: ${stderr}`);
}

for (const found of stage(release, version, mkdtempSync(join(tmpdir(), "ocel-npm-")))) {
  if (isPublished(found)) {
    console.log(`${found.name}@${version} is already on npm`);
    continue;
  }
  const how = values["dry-run"] ? "--dry-run" : "--provenance";
  execFileSync("npm", ["publish", "--access", "public", "--tag", tag, how], { cwd: found.dir, stdio: "inherit" });
}
