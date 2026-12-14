import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

export const version = "1.2.3";

export const scratch = () => mkdtempSync(join(tmpdir(), "ocel-cli-"));

export function fakeRelease(program = `#!/bin/sh\necho "ocel ${version} $*"\n`) {
  const releases = scratch();
  const dir = join(releases, "download", `v${version}`);
  mkdirSync(dir, { recursive: true });
  const work = scratch();
  writeFileSync(join(work, "ocel"), program);
  chmodSync(join(work, "ocel"), 0o755);
  writeFileSync(join(work, "ocel.exe"), "");
  const lines = [
    "darwin_arm64.tar.gz",
    "darwin_amd64.tar.gz",
    "linux_arm64.tar.gz",
    "linux_amd64.tar.gz",
    "windows_amd64.zip",
  ].map((target) => {
    const name = `ocel_${version}_${target}`;
    if (target.endsWith(".zip")) execFileSync("zip", ["-q", join(dir, name), "ocel.exe"], { cwd: work });
    else execFileSync("tar", ["-czf", join(dir, name), "-C", work, "ocel"]);
    return `${createHash("sha256")
      .update(readFileSync(join(dir, name)))
      .digest("hex")}  ${name}\n`;
  });
  writeFileSync(join(dir, "checksums.txt"), lines.join(""));
  return { releases, dir };
}

export function breakChecksums(dir: string) {
  const path = join(dir, "checksums.txt");
  writeFileSync(path, readFileSync(path, "utf8").replaceAll(/^[0-9a-f]{64}/gm, "0".repeat(64)));
}
