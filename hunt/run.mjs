import { spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const [caseId, osTag] = process.argv.slice(2);
const here = dirname(fileURLToPath(import.meta.url));
const spec = JSON.parse(readFileSync(join(here, "cases.json"), "utf8")).find((c) => c.id === caseId);
if (!spec) throw new Error(`no case ${caseId}`);

const temp = process.env.RUNNER_TEMP ?? join(here, "..", ".hunt-tmp");
const repoDir = join(temp, spec.cloneDir ?? "app");
const out = join(temp, "out");
mkdirSync(out, { recursive: true });
const log = (line) => console.log(`[hunt] ${line}`);

const sh = (command, cwd, { allowFail = false, timeout = 30 * 60_000, capture = false } = {}) => {
  log(`$ ${command}   (in ${relative(repoDir, cwd) || "."})`);
  const started = Date.now();
  const result = spawnSync(command, {
    cwd,
    shell: true,
    stdio: capture ? ["ignore", "pipe", "pipe"] : "inherit",
    encoding: "utf8",
    timeout,
    maxBuffer: 256 * 1024 * 1024,
  });
  const seconds = Math.round((Date.now() - started) / 1000);
  if (capture) {
    process.stdout.write(result.stdout ?? "");
    process.stderr.write(result.stderr ?? "");
  }
  if (result.status !== 0 && !allowFail) throw new Error(`${command} exited ${result.status ?? result.signal}`);
  return { status: result.status, seconds, stdout: result.stdout ?? "", stderr: result.stderr ?? "" };
};

const result = { id: caseId, os: osTag, framework: spec.framework, repo: spec.repo, sha: spec.sha, dir: spec.dir, steps: {} };
const save = () => writeFileSync(join(out, "result.json"), JSON.stringify(result, null, 2));

const installCommand = (root) => {
  if (spec.install) return spec.install;
  const has = (file) => existsSync(join(root, file));
  if (has("pnpm-lock.yaml")) return "pnpm install --frozen-lockfile || pnpm install --no-frozen-lockfile";
  if (has("yarn.lock")) return has(".yarnrc.yml") ? "yarn install --immutable || yarn install" : "yarn install --frozen-lockfile || yarn install";
  if (has("bun.lock") || has("bun.lockb")) return "bun install --frozen-lockfile || bun install";
  if (has("package-lock.json")) return "npm ci || npm install";
  return "npm install";
};

const readEnvFile = (file) => (existsSync(file) ? readFileSync(file, "utf8") : "");

const listFiles = (dir) => {
  const lines = [];
  let total = 0;
  const walk = (current) => {
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const path = join(current, entry.name);
      if (entry.isDirectory()) walk(path);
      else {
        const size = entry.isFile() ? statSync(path).size : 0;
        total += size;
        lines.push(`${size}\t${relative(dir, path)}${entry.isSymbolicLink() ? " (link)" : ""}`);
      }
    }
  };
  if (existsSync(dir)) walk(dir);
  return { lines, total };
};

const probe = async (url, path) => {
  const started = Date.now();
  try {
    const response = await fetch(url + path, { redirect: "manual", signal: AbortSignal.timeout(35_000) });
    const body = await response.text();
    return {
      path,
      status: response.status,
      ms: Date.now() - started,
      type: response.headers.get("content-type"),
      location: response.headers.get("location"),
      body: body.slice(0, 400),
    };
  } catch (error) {
    return { path, error: String(error), ms: Date.now() - started };
  }
};

try {
  mkdirSync(repoDir, { recursive: true });
  sh("git init -q", repoDir);
  sh(`git remote add origin https://github.com/${spec.repo}.git`, repoDir);
  sh(`git fetch -q --depth 1 origin ${spec.sha}`, repoDir);
  sh("git checkout -q FETCH_HEAD", repoDir);

  const root = join(repoDir, spec.root ?? ".");
  const appDir = join(repoDir, spec.dir);

  for (const [from, to] of spec.copy ?? []) cpSync(join(repoDir, from), join(repoDir, to));
  for (const { file, find, replace } of spec.patch ?? []) {
    const path = join(repoDir, file);
    const before = readFileSync(path, "utf8");
    if (!before.includes(find)) throw new Error(`patch: ${find} not in ${file}`);
    writeFileSync(path, before.replace(find, replace));
  }
  for (const [file, text] of Object.entries(spec.append ?? {})) {
    const path = join(repoDir, file);
    writeFileSync(path, `${existsSync(path) ? readFileSync(path, "utf8") : ""}\n${text}\n`);
  }
  if (spec.setup) sh(spec.setup, repoDir);

  let install = sh(installCommand(root), root, { allowFail: true });
  if (install.status !== 0 && existsSync(join(root, "pnpm-lock.yaml")) && !spec.install) {
    Object.assign(process.env, {
      npm_config_dangerously_allow_all_builds: "true",
      pnpm_config_dangerously_allow_all_builds: "true",
      npm_config_strict_dep_builds: "false",
      pnpm_config_strict_dep_builds: "false",
    });
    install = sh(installCommand(root), root, { allowFail: true });
  }
  result.steps.install = { command: installCommand(root), status: install.status, seconds: install.seconds };
  save();
  if (install.status !== 0) throw new Error("install failed");

  const ocelJson = join(appDir, "ocel.json");
  const existing = existsSync(ocelJson) ? JSON.parse(readFileSync(ocelJson, "utf8")) : {};
  const config = { ...existing, name: `hunt-${caseId}-${osTag}`, provider: "aws", ...spec.ocel };
  writeFileSync(ocelJson, JSON.stringify(config, null, 2));
  result.ocelJson = config;

  let env = spec.envFrom ? readEnvFile(join(appDir, spec.envFrom)) : "";
  if (!spec.keepEmptyEnv) env = env.split(/\r?\n/).filter((line) => !/^\s*(export\s+)?[A-Za-z_][A-Za-z0-9_]*\s*=\s*(""|'')?\s*$/.test(line)).join("\n");
  for (const [name, value] of Object.entries(spec.env ?? {})) env += `\n${name}=${value}`;
  if (env.trim()) writeFileSync(join(appDir, ".env.production"), `${env.trim()}\n`);

  const deploy = sh("ocel deploy --verbose", appDir, { allowFail: true, capture: true, timeout: 35 * 60_000 });
  const transcript = `${deploy.stdout}\n${deploy.stderr}`;
  writeFileSync(join(out, "deploy.log"), transcript);
  const urls = transcript.match(/https:\/\/[a-z0-9.-]+\.(on\.aws|cloudfront\.net)\S*/g) ?? [];
  result.steps.deploy = {
    status: deploy.status,
    seconds: deploy.seconds,
    url: urls.at(-1),
    errors: transcript.split("\n").filter((line) => /^(Error|Hint|Log|Warning|warning|!)\b|^\s*!\s/.test(line.trim())).slice(0, 40),
  };
  save();

  if (existsSync(join(appDir, ".ocel"))) {
    if (existsSync(join(appDir, ".ocel", "runs"))) cpSync(join(appDir, ".ocel", "runs"), join(out, "runs"), { recursive: true });
    const { lines, total } = listFiles(join(appDir, ".ocel", "output"));
    writeFileSync(join(out, "output-files.txt"), lines.sort().join("\n"));
    result.output = { files: lines.length, bytes: total };
  }

  if (deploy.status === 0 && result.steps.deploy.url) {
    const url = result.steps.deploy.url.replace(/\/$/, "");
    result.probes = [];
    for (const path of spec.probes ?? ["/"]) result.probes.push(await probe(url, path));
    result.probesWarm = [];
    for (const path of spec.probes ?? ["/"]) result.probesWarm.push(await probe(url, path));
  }
  const failed = [...(result.probes ?? []), ...(result.probesWarm ?? [])].some((p) => p.error || p.status >= 500);
  if (failed) {
    const prefix = `/aws/lambda/web/ocel-hunt-${caseId}-${osTag}`.slice(0, 40);
    const groups = sh(`aws logs describe-log-groups --log-group-name-prefix ${prefix} --query "logGroups[].logGroupName" --output text`, appDir, { allowFail: true, capture: true }).stdout.trim().split(/\s+/).filter(Boolean);
    for (const group of groups.filter((g) => !g.endsWith(".local"))) {
      const events = sh(`aws logs filter-log-events --log-group-name ${group} --limit 200 --query "events[].message" --output text`, appDir, { allowFail: true, capture: true }).stdout;
      writeFileSync(join(out, "function.log"), events);
      result.functionLog = events.split(/\t|\n/).filter((line) => /error|Error|ERR|warn|fail/i.test(line)).slice(0, 25);
    }
  }
  result.ok = deploy.status === 0;
} catch (error) {
  result.ok = false;
  result.harnessError = String(error?.message ?? error);
} finally {
  save();
  console.log(JSON.stringify(result, null, 2));
}
process.exit(result.ok ? 0 : 1);
