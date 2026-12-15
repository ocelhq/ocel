import Link from "next/link";
import { siExpress, siFastify, siHono, siKoa, siNestjs, siNextdotjs, siNodedotjs } from "simple-icons";

const frameworks = [
  ["Next.js", "nextjs", siNextdotjs],
  ["NestJS", "nestjs", siNestjs],
  ["Express", "express", siExpress],
  ["Hono", "hono", siHono],
  ["Fastify", "node", siFastify],
  ["Koa", "node", siKoa],
  ["Node.js", "node", siNodedotjs],
] as const;

const features = [
  {
    works: "Next.js",
    title: "Caching and ISR",
    what: "CloudFront keeps static pages until your app revalidates them.",
    chips: ["revalidateTag", '"use cache"'],
  },
  {
    works: "Next.js",
    title: "Image optimization",
    what: "Images are resized on the first request, then served from cache.",
    chips: ["next/image"],
  },
  {
    works: "Next.js",
    title: "Middleware",
    what: "It runs inside your app's function, so there's no second one to wait for.",
    chips: ["proxy.ts", "middleware.ts"],
  },
  {
    works: "Next.js",
    title: "Skew protection",
    what: "Tabs opened before a deploy keep working on the old release.",
    chips: ["last 9 releases"],
  },
  {
    works: "Every framework",
    title: "Streaming",
    what: "Visitors get each part of a response as soon as your app sends it.",
    chips: ["<Suspense>", "response.write()"],
  },
  {
    works: "Every framework",
    title: "Native packages",
    what: "Packages with compiled code are swapped for their Linux builds.",
    chips: ["sharp"],
  },
  {
    works: "Every framework",
    title: "Monorepos",
    what: "Packages your app uses from the same workspace go with it.",
    chips: ["workspace:*"],
  },
  {
    works: "Every framework",
    title: "Safe releases",
    what: "If a new release doesn't start, the old one stays live.",
    chips: ["health check"],
  },
];

const cell = "relative flex flex-col bg-fd-background p-6";
const label = "font-mono text-[12px] text-fd-muted-foreground";
const name = "mt-2 font-heading text-[17px] font-semibold tracking-[-0.01em] text-fd-foreground";
const description = "mt-1.5 mb-5 text-[15px] leading-[1.55] text-pretty text-fd-muted-foreground";

function Cross({ at }: { at: number }) {
  if (at % 3 === 2 || at > 5) return null;
  return (
    <span
      aria-hidden
      className="pointer-events-none absolute -right-[5px] -bottom-[5px] z-10 hidden size-[9px] bg-[linear-gradient(currentColor,currentColor),linear-gradient(currentColor,currentColor)] bg-[length:9px_1px,1px_9px] bg-center bg-no-repeat text-fd-muted-foreground lg:block"
    />
  );
}

export function Features() {
  return (
    <ul className="grid gap-px border border-fd-border bg-fd-border sm:grid-cols-2 lg:grid-cols-3">
      <li className={`${cell} sm:max-lg:col-span-2`}>
        <span className={label}>Detected</span>
        <h3 className={name}>Your framework</h3>
        <p className={description}>Ocel finds it from your code and builds it. Any Node.js server works.</p>
        <div className="mt-auto flex flex-wrap gap-4">
          {frameworks.map(([title, page, { path }]) => (
            <Link
              key={title}
              href={`/docs/frameworks/${page}`}
              aria-label={title}
              title={title}
              className="text-fd-foreground transition-opacity hover:opacity-60"
            >
              <svg aria-hidden="true" viewBox="0 0 24 24" className="size-5 fill-current">
                <path d={path} />
              </svg>
            </Link>
          ))}
        </div>
        <Cross at={0} />
      </li>
      {features.map(({ works, title, what, chips }, index) => (
        <li key={title} className={cell}>
          <span className={label}>{works}</span>
          <h3 className={name}>{title}</h3>
          <p className={description}>{what}</p>
          <div className="mt-auto flex flex-wrap gap-2">
            {chips.map((chip) => (
              <code
                key={chip}
                className="border border-fd-border bg-fd-card px-2 py-0.5 font-mono text-[12px] text-fd-foreground"
              >
                {chip}
              </code>
            ))}
          </div>
          <Cross at={index + 1} />
        </li>
      ))}
    </ul>
  );
}
