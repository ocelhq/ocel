import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { join } from "node:path";
import { test } from "node:test";

import { type Complete, withServedPaths } from "../src/complete.ts";

test("a static file Next.js lists with Windows separators is served at its URL path", () => {
  const distDir = join("app", ".next");
  const complete = {
    distDir,
    config: { basePath: "" },
    outputs: {
      pages: [],
      pagesApi: [],
      staticFiles: [
        { pathname: "/_next/static/chunks\\main.js", filePath: join(distDir, "static", "chunks", "main.js") },
        {
          pathname: "/_next/static/\\BUILD\\_buildManifest.js",
          filePath: join(distDir, "static", "BUILD", "_buildManifest.js"),
        },
      ],
    },
  } as unknown as Complete;
  const served = withServedPaths(complete, createRequire(import.meta.url));
  assert.deepEqual(
    served.outputs.staticFiles.map((file) => file.pathname),
    ["/_next/static/chunks/main.js", "/_next/static/BUILD/_buildManifest.js"],
  );
});
