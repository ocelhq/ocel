import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { cpSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { basename, dirname, join } from "node:path";

const here = import.meta.dirname;
const repository = join(here, "../..");

const platforms = [
  { os: "darwin", cpu: "arm64", archive: "darwin_arm64.tar.gz" },
  { os: "darwin", cpu: "x64", archive: "darwin_amd64.tar.gz" },
  { os: "linux", cpu: "arm64", archive: "linux_arm64.tar.gz" },
  { os: "linux", cpu: "x64", archive: "linux_amd64.tar.gz" },
  { os: "win32", cpu: "x64", archive: "windows_amd64.zip" },
];

export type Package = { name: string; version: string; dir: string };

export function stage(release: string, version: string, out: string): Package[] {
  const main = JSON.parse(readFileSync(join(here, "package.json"), "utf8"));
  const checksums = readFileSync(join(release, "checksums.txt"), "utf8");
  const write = (name: string, manifest: object): Package => {
    const dir = join(out, name);
    mkdirSync(join(dir, "bin"), { recursive: true });
    cpSync(join(repository, "LICENSE"), join(dir, "LICENSE"));
    writeFileSync(join(dir, "package.json"), `${JSON.stringify({ ...manifest, name, version }, null, 2)}\n`);
    return { name, version, dir };
  };

  const binaries = platforms.map(({ os, cpu, archive }) => {
    const path = join(release, `ocel_${version}_${archive}`);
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
    extract(path, join(staged.dir, "bin"));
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

function extract(path: string, into: string) {
  const archive = basename(path);
  const zip = archive.endsWith(".zip");
  const [program, args] =
    zip && process.platform !== "win32"
      ? ["unzip", ["-q", archive, "ocel.exe", "-d", into]]
      : ["tar", ["-xf", archive, "-C", into, zip ? "ocel.exe" : "ocel"]];
  execFileSync(program, args, { cwd: dirname(path) });
}

function check(path: string, checksums: string) {
  const sum = createHash("sha256").update(readFileSync(path)).digest("hex");
  const name = basename(path);
  if (!checksums.split("\n").includes(`${sum}  ${name}`)) throw new Error(`${name} doesn't match checksums.txt`);
}
