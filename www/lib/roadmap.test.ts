import assert from "node:assert/strict";
import { test } from "node:test";

import { toRoadmap } from "./roadmap.ts";

const schema = {
  properties: {
    Area: { select: { options: [{ name: "Deploy" }, { name: "Operate" }, { name: "Launch" }] } },
    Stage: {
      status: {
        options: [
          { id: "1", name: "Maybe" },
          { id: "2", name: "Next" },
          { id: "3", name: "Now" },
          { id: "4", name: "Shipped" },
        ],
        groups: [
          { name: "To-do", option_ids: ["1", "2"] },
          { name: "In progress", option_ids: ["3"] },
          { name: "Complete", option_ids: ["4"] },
        ],
      },
    },
  },
};

const row = (name: string, area: string | null, stage: string | null) => ({
  properties: {
    Name: { title: [{ plain_text: name.slice(0, 2) }, { plain_text: name.slice(2) }] },
    Area: { select: area ? { name: area } : null },
    Stage: { status: stage ? { name: stage } : null },
  },
});

test("the columns are Notion's areas in Notion's order, without the empty ones", () => {
  const rows = [row("Logs", "Operate", "Next"), row("Domains", "Deploy", "Next")];
  assert.deepEqual(
    toRoadmap(schema, rows).map(({ area }) => area),
    ["Deploy", "Operate"],
  );
});

test("an item's status is the group its stage is in, completed first", () => {
  const rows = [
    row("Rollback", "Deploy", "Maybe"),
    row("Domains", "Deploy", "Next"),
    row("Variables", "Deploy", "Now"),
    row("Destroy", "Deploy", "Shipped"),
  ];
  assert.deepEqual(toRoadmap(schema, rows), [
    {
      area: "Deploy",
      items: [
        { name: "Destroy", status: "Completed" },
        { name: "Variables", status: "In progress" },
        { name: "Rollback", status: "Not started" },
        { name: "Domains", status: "Not started" },
      ],
    },
  ]);
});

test("an item without an area or a stage is left out", () => {
  assert.deepEqual(toRoadmap(schema, [row("Console", null, "Next"), row("Console", "Operate", null)]), []);
});
