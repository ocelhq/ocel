import { build } from "esbuild";

await build({
  entryPoints: ["src/index.ts"],
  outfile: "dist/adapter.mjs",
  bundle: true,
  platform: "node",
  format: "esm",
  minify: true,
});
