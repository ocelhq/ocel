import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import process from "node:process";

const clone = process.env.NEXTJS_DIR;
if (!clone) {
  console.error("set NEXTJS_DIR to a clone of Next.js that is installed and built");
  process.exit(1);
}

const here = import.meta.dirname;
const dir = mkdtempSync(join(tmpdir(), "ocel-nextjs-"));
const build = join(dir, "buildnextjs");
const run = (command, args, options) => {
  const { status } = spawnSync(command, args, { stdio: "inherit", ...options });
  if (status !== 0) process.exit(status ?? 1);
};

process.on("exit", () => rmSync(dir, { recursive: true, force: true }));
run("go", ["build", "-o", build, "./cli/internal/build/node/buildnextjs"], { cwd: join(here, "../..") });
const asked = process.argv.slice(2);
run("node", ["run-tests.js", "-c", "4", "--retries", "1", ...(asked.length > 0 ? asked : ["--type", "e2e"])], {
  cwd: clone,
  env: {
    ...process.env,
    HEADLESS: "true",
    IS_TURBOPACK_TEST: "1",
    NEXT_E2E_TEST_TIMEOUT: "60000",
    NEXT_ENABLE_ADAPTER: "1",
    NEXT_EXTERNAL_TESTS_FILTERS: "test/deploy-tests-manifest.json",
    NEXT_TELEMETRY_DISABLED: "1",
    NEXT_TEST_CI: "1",
    NEXT_TEST_CLEANUP_SCRIPT_PATH: join(here, "cleanup.mjs"),
    NEXT_TEST_DEPLOY_LOGS_SCRIPT_PATH: join(here, "logs.mjs"),
    NEXT_TEST_DEPLOY_SCRIPT_PATH: join(here, "deploy.mjs"),
    NEXT_TEST_JOB: "1",
    NEXT_TEST_MODE: "deploy",
    OCEL_BUILD_NEXTJS: build,
    TMPDIR: dir,
  },
});
