import { globSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { compile } from "@mdx-js/mdx";
import { frontmatter } from "fumadocs-core/content/md/frontmatter";

const docs = join(import.meta.dirname, "../content/docs");

for (const file of globSync("**/*.mdx", { cwd: docs })) {
  test(`${file} compiles`, async () => {
    const path = join(docs, file);
    const { content } = frontmatter(readFileSync(path, "utf8"));
    await compile({ path, value: content });
  });
}
