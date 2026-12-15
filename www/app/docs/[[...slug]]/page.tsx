import { DocsBody, DocsDescription, DocsPage, DocsTitle } from "fumadocs-ui/layouts/docs/page";
import components from "fumadocs-ui/mdx";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { Install } from "@/components/install";
import { PageActions } from "@/components/page-actions";
import { Terminal } from "@/components/terminal-output";
import { markdownUrl } from "@/lib/llms";
import { source } from "@/lib/source";

type Props = PageProps<"/docs/[[...slug]]">;

async function find(props: Props) {
  const { slug } = await props.params;
  return source.getPage(slug) ?? notFound();
}

export default async function Page(props: Props) {
  const { url, data } = await find(props);
  const { title, description } = data;
  const { toc, body: Body } = await data.load();
  return (
    <DocsPage toc={toc}>
      <div className="flex items-center justify-between gap-4">
        <DocsTitle>{title}</DocsTitle>
        <PageActions markdown={markdownUrl(url)} />
      </div>
      <DocsDescription className="mb-0">{description}</DocsDescription>
      <DocsBody>
        <Body components={{ ...components, Install, Terminal }} />
      </DocsBody>
    </DocsPage>
  );
}

export const generateStaticParams = () => source.generateParams();

export async function generateMetadata(props: Props): Promise<Metadata> {
  const { url, data } = await find(props);
  return { title: data.title, description: data.description, alternates: { canonical: url } };
}
