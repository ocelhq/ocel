import { execFileSync } from "node:child_process";
import { cpSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

import { stage } from "./stage.ts";

const release = resolve(process.argv[2] ?? "dist");
const { version } = JSON.parse(readFileSync(join(release, "metadata.json"), "utf8"));
const work = mkdtempSync(join(tmpdir(), "ocel-install-"));

const installed: Record<string, string[]> = {};

const modules = join(work, "node_modules");
stage(release, version, modules);
installed.npm = [process.execPath, join(modules, "@ocel/cli/bin/ocel.js")];

if (process.platform !== "win32") {
  cpSync(release, join(work, "releases/download", `v${version}`), { recursive: true });
  execFileSync("sh", [join(import.meta.dirname, "../../www/public/install.sh")], {
    stdio: "inherit",
    env: {
      ...process.env,
      HOME: work,
      OCEL_VERSION: version,
      OCEL_RELEASES: pathToFileURL(join(work, "releases")).href,
    },
  });
  installed["install.sh"] = [join(work, ".local/bin/ocel")];
}

for (const [how, [program = "", ...args]] of Object.entries(installed)) {
  const answer = execFileSync(program, [...args, "--version"], { encoding: "utf8" }).trim();
  console.log(`${how}: ${answer}`);
  if (!answer.startsWith("ocel v")) throw new Error(`the ocel that ${how} installed doesn't know its version`);
}
