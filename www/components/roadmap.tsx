import type { Item, Roadmap } from "@/lib/roadmap";

const columns = ["Now", "Next", "Later"] as const;

function Items({ items }: { items: Item[] }) {
  return (
    <ul className="m-0 list-none p-0">
      {items.map(({ name, summary, discussion }) => (
        <li key={name} className="border-t border-border py-4">
          <h4 className="font-heading text-[17px] font-semibold text-foreground">
            {discussion ? (
              <a href={discussion} className="border-b-[1.5px] border-electric">
                {name}
              </a>
            ) : (
              name
            )}
          </h4>
          <p className="mt-1 text-[15px] leading-[1.55] text-pretty text-muted-foreground">{summary}</p>
        </li>
      ))}
    </ul>
  );
}

export function RoadmapColumns({ roadmap }: { roadmap: Roadmap }) {
  return (
    <div className="grid gap-x-8 gap-y-10 md:grid-cols-3">
      {columns.map((stage) => (
        <div key={stage}>
          <h3 className="mb-3 text-[1.375rem] font-semibold tracking-[-0.03em] text-foreground">{stage}</h3>
          <Items items={roadmap[stage]} />
        </div>
      ))}
    </div>
  );
}
