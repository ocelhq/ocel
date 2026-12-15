import { notFound } from "next/navigation";

import { docsForAgents } from "@/lib/llms";
import { source } from "@/lib/source";

export const dynamic = "force-static";

export async function GET(_request: Request, { params }: RouteContext<"/llms.mdx/docs/[[...slug]]">) {
  const { slug } = await params;
  const page = source.getPage(slug) ?? notFound();
  return new Response(await docsForAgents.page(page), { headers: { "content-type": "text/markdown; charset=utf-8" } });
}

export const generateStaticParams = () => source.generateParams();
