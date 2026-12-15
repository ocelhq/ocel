const source = "https://api.notion.com/v1/data_sources/436c6743-3ed1-814b-85e4-000b9b647a2b";
const fiveMinutes = 300;

export const statuses = ["Completed", "In progress", "Not started"] as const;

export type Status = (typeof statuses)[number];
export type Column = { area: string; items: { name: string; status: Status }[] };

const statusOfGroup: Record<string, Status> = {
  Complete: "Completed",
  "In progress": "In progress",
  "To-do": "Not started",
};

type Schema = {
  properties: {
    Area: { select: { options: { name: string }[] } };
    Stage: {
      status: { options: { id: string; name: string }[]; groups: { name: string; option_ids: string[] }[] };
    };
  };
};
type Row = {
  properties: {
    Name: { title: { plain_text: string }[] };
    Area: { select: { name: string } | null };
    Stage: { status: { name: string } | null };
  };
};

export async function readRoadmap(token = process.env.NOTION_TOKEN): Promise<Column[] | undefined> {
  if (!token) {
    console.warn("NOTION_TOKEN isn't set, so the page has no roadmap");
    return undefined;
  }
  const [schema, { results }] = await Promise.all([
    ask<Schema>(token, source),
    ask<{ results: Row[] }>(token, `${source}/query`, {
      filter: { property: "Public", checkbox: { equals: true } },
      sorts: [{ property: "Order", direction: "ascending" }],
      page_size: 100,
    }),
  ]);
  return toRoadmap(schema, results);
}

async function ask<Answer>(token: string, url: string, body?: object): Promise<Answer> {
  const response = await fetch(url, {
    method: body ? "POST" : "GET",
    headers: { authorization: `Bearer ${token}`, "content-type": "application/json", "notion-version": "2026-03-11" },
    body: body && JSON.stringify(body),
    next: { revalidate: fiveMinutes },
  });
  if (!response.ok) throw new Error(`Notion answered ${response.status} for the roadmap`);
  return response.json();
}

export function toRoadmap({ properties: { Area, Stage } }: Schema, rows: Row[]): Column[] {
  const statusOf = (stage?: string) => {
    const option = Stage.status.options.find(({ name }) => name === stage);
    const group = Stage.status.groups.find(({ option_ids }) => option && option_ids.includes(option.id));
    return group && statusOfGroup[group.name];
  };
  return Area.select.options
    .map(({ name: area }) => {
      const items = rows
        .filter(({ properties }) => properties.Area.select?.name === area)
        .map(({ properties }) => ({
          name: properties.Name.title.map(({ plain_text }) => plain_text).join(""),
          status: statusOf(properties.Stage.status?.name),
        }));
      return {
        area,
        items: statuses.flatMap((status) => items.flatMap((i) => (i.status === status ? [{ ...i, status }] : []))),
      };
    })
    .filter(({ items }) => items.length > 0);
}
