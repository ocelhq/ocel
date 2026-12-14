import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { cpSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const here = import.meta.dirname;
const repository = join(here, "../..");
const licences = ["LICENSE", "NOTICE"];

const platforms = [
  { os: "darwin", cpu: "arm64", archive: "darwin_arm64" },
  { os: "darwin", cpu: "x64", archive: "darwin_amd64" },
  { os: "linux", cpu: "arm64", archive: "linux_arm64" },
  { os: "linux", cpu: "x64", archive: "linux_amd64" },
];

export type Package = { name: string; version: string; dir: string };

export function stage(release: string, version: string, out: string): Package[] {
  const main = JSON.parse(readFileSync(join(here, "package.json"), "utf8"));
  const checksums = readFileSync(join(release, "checksums.txt"), "utf8");
  const write = (name: string, manifest: object): Package => {
    const dir = join(out, name);
    mkdirSync(join(dir, "bin"), { recursive: true });
    for (const file of licences) cpSync(join(repository, file), join(dir, file));
    writeFileSync(join(dir, "package.json"), `${JSON.stringify({ ...manifest, name, version }, null, 2)}\n`);
    return { name, version, dir };
  };

  const binaries = platforms.map(({ os, cpu, archive }) => {
    const path = join(release, `ocel_${version}_${archive}.tar.gz`);
    check(path, checksums);
    const { license, repository, homepage } = main;
    const name = `${main.name}-${os}-${cpu}`;
    const staged = write(name, {
      description: `ocel for ${os}-${cpu}`,
      license,
      repository,
      homepage,
      os: [os],
      cpu: [cpu],
    });
    execFileSync("tar", ["-xzf", path, "-C", join(staged.dir, "bin"), "ocel"]);
    return staged;
  });

  const { scripts, ...manifest } = main;
  const cli = write(main.name, {
    ...manifest,
    optionalDependencies: Object.fromEntries(binaries.map(({ name }) => [name, version])),
  });
  for (const file of ["bin", "README.md"]) cpSync(join(here, file), join(cli.dir, file), { recursive: true });
  return [...binaries, cli];
}

function check(path: string, checksums: string) {
  const sum = createHash("sha256").update(readFileSync(path)).digest("hex");
  const name = path.slice(path.lastIndexOf("/") + 1);
  if (!checksums.split("\n").includes(`${sum}  ${name}`)) throw new Error(`${name} doesn't match checksums.txt`);
}
