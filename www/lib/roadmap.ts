const query = "https://api.notion.com/v1/data_sources/436c6743-3ed1-814b-85e4-000b9b647a2b/query";
const hour = 3600;

const stages = ["Now", "Next", "Later", "Shipped"] as const;

export type Stage = (typeof stages)[number];
export type Item = { name: string; summary: string; discussion?: string };
export type Roadmap = Record<Stage, Item[]>;

type Text = { plain_text: string }[];
type Row = {
  properties: {
    Name: { title: Text };
    Summary: { rich_text: Text };
    Stage: { status: { name: string } | null };
    Discussion: { url: string | null };
  };
};

export async function readRoadmap(token = process.env.NOTION_TOKEN): Promise<Roadmap | undefined> {
  if (!token) {
    console.warn("NOTION_TOKEN isn't set, so the page has no roadmap");
    return undefined;
  }
  const response = await fetch(query, {
    method: "POST",
    headers: { authorization: `Bearer ${token}`, "content-type": "application/json", "notion-version": "2026-03-11" },
    body: JSON.stringify({
      filter: { property: "Public", checkbox: { equals: true } },
      sorts: [{ property: "Order", direction: "ascending" }],
      page_size: 100,
    }),
    next: { revalidate: hour },
  });
  if (!response.ok) throw new Error(`Notion answered ${response.status} for the roadmap`);
  const { results } = (await response.json()) as { results: Row[] };
  return toRoadmap(results);
}

export function toRoadmap(rows: Row[]): Roadmap {
  const roadmap: Roadmap = { Now: [], Next: [], Later: [], Shipped: [] };
  for (const { properties } of rows) {
    const stage = stages.find((name) => name === properties.Stage.status?.name);
    if (!stage) continue;
    roadmap[stage].push({
      name: plain(properties.Name.title),
      summary: plain(properties.Summary.rich_text),
      discussion: properties.Discussion.url ?? undefined,
    });
  }
  return roadmap;
}

const plain = (text: Text) => text.map(({ plain_text }) => plain_text).join("");
