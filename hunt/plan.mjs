import { appendFileSync, readFileSync } from "node:fs";

const plan = JSON.parse(readFileSync("hunt/plan.json", "utf8"));
const cases = JSON.parse(readFileSync("hunt/cases.json", "utf8"));
const tags = { "ubuntu-latest": "l", "macos-latest": "m", "windows-latest": "w" };
const picked = plan.cases === "all" ? cases.map((c) => c.id) : plan.cases;
for (const id of picked) if (!cases.some((c) => c.id === id)) throw new Error(`unknown case ${id}`);
const include = plan.os.flatMap((os) => picked.map((id) => ({ os, tag: tags[os], case: id })));
const out = process.env.GITHUB_OUTPUT;
appendFileSync(out, `mode=${plan.mode}\n`);
appendFileSync(out, `matrix=${JSON.stringify({ include })}\n`);
console.log(plan.mode, JSON.stringify(include, null, 1));
