import { build } from "esbuild";

await build({
  entryPoints: ["src/index.ts"],
  outfile: "dist/platform.mjs",
  bundle: true,
  platform: "node",
  format: "esm",
  minify: true,
  target: "node24",
});
