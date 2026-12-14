import assert from "node:assert/strict";
import { test } from "node:test";

import { toRoadmap } from "./roadmap.ts";

const row = (name: string, stage: string | null, discussion: string | null = null) => ({
  properties: {
    Name: { title: [{ plain_text: name }] },
    Summary: { rich_text: [{ plain_text: "Serve it from " }, { plain_text: "your domain." }] },
    Stage: { status: stage ? { name: stage } : null },
    Discussion: { url: discussion },
  },
});

test("rows are grouped by stage, in the order Notion gives them", () => {
  const roadmap = toRoadmap([row("Domains", "Next", "https://github.com/ocelhq/ocel/issues/1"), row("Logs", "Next")]);
  assert.deepEqual(roadmap.Next, [
    { name: "Domains", summary: "Serve it from your domain.", discussion: "https://github.com/ocelhq/ocel/issues/1" },
    { name: "Logs", summary: "Serve it from your domain.", discussion: undefined },
  ]);
});

test("a row in a stage the page doesn't show is left out", () => {
  assert.deepEqual(toRoadmap([row("Console", "Maybe"), row("VPC", "Not planned"), row("New", null)]), {
    Now: [],
    Next: [],
    Later: [],
    Shipped: [],
  });
});
