import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { build } from "vite";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../src/runtime/rpc", () => ({
  rpc: { resource: { declare: vi.fn(() => Promise.resolve({})) } },
}));

const { task } = await import("../src/task/index.js");
const { topic } = await import("../src/topic/index.js");
const { worker } = await import("../src/worker/index.js");

async function bundleTasks(outDir: string): Promise<{ evaluate: () => void }> {
  await build({
    configFile: false,
    logLevel: "silent",
    resolve: {
      alias: {
        "#connect-transport": fileURLToPath(
          new URL("../src/runtime/connect-transport.ts", import.meta.url),
        ),
      },
    },
    ssr: { noExternal: true },
    build: {
      ssr: fileURLToPath(new URL("./fixtures/bundled/tasks.ts", import.meta.url)),
      outDir,
      rollupOptions: { output: { entryFileNames: "chunk.mjs" } },
    },
  });
  return import(/* @vite-ignore */ pathToFileURL(join(outDir, "chunk.mjs")).href);
}

describe("declaring a run twice", () => {
  beforeEach(() => {
    vi.stubEnv("OCEL_PHASE", "");
  });

  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("refuses a second task of the same name declared elsewhere", () => {
    task("twice-task", { run: async () => {} });

    expect(() => task("twice-task", { run: async () => {} })).toThrow(
      'task "twice-task" is declared twice, and a task is declared once',
    );
  });

  it("refuses a second consumer of the same name on one topic declared elsewhere", () => {
    const orders = topic("twice-topic");
    orders.consumer("bill", async () => {});

    expect(() => orders.consumer("bill", async () => {})).toThrow(
      'consumer "bill" of topic "twice-topic" is declared twice, and a consumer is declared once',
    );
  });

  it("refuses a second worker of the same name declared elsewhere", () => {
    worker("twice-worker");

    expect(() => worker("twice-worker")).toThrow(
      'worker "twice-worker" is declared twice, and a worker is declared once',
    );
  });

  it("takes the same declaration evaluated again, as a module loaded twice does", () => {
    const declareAgain = () => task("reloaded-task", { run: async () => {} });
    declareAgain();

    expect(declareAgain).not.toThrow();
  });

  it("takes one declaration a bundler copied into two chunks, each loaded by its own route", async () => {
    const dir = await mkdtemp(join(tmpdir(), "ocel-bundled-"));
    try {
      const first = await bundleTasks(join(dir, "first"));
      const second = await bundleTasks(join(dir, "second"));
      first.evaluate();

      expect(() => second.evaluate()).not.toThrow();
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });

  it("takes a second declaration during discovery, which the dev server refuses instead", () => {
    vi.stubEnv("OCEL_PHASE", "discovery");
    worker("discovered-worker");

    expect(() => worker("discovered-worker")).not.toThrow();
  });
});
