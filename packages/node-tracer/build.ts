import { build } from "esbuild";

const commonjsGlobals = [
  'import { createRequire } from "node:module";',
  'import { fileURLToPath } from "node:url";',
  "const require = createRequire(import.meta.url);",
  "const __filename = fileURLToPath(import.meta.url);",
  'const __dirname = fileURLToPath(new URL(".", import.meta.url));',
].join("");

await build({
  entryPoints: ["src/index.ts"],
  outfile: "dist/index.mjs",
  bundle: true,
  platform: "node",
  format: "esm",
  minify: true,
  external: ["nock", "aws-sdk", "mock-aws-s3"],
  loader: { ".html": "empty" },
  banner: { js: commonjsGlobals },
});
