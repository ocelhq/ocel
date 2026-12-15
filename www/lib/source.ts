import { loader } from "fumadocs-core/source";
import { applyMdxPreset } from "fumadocs-mdx/config";
import { defineDocs } from "fumadocs-mdx/macro";
import { Activity, BookOpen, Globe, Network } from "lucide-react";
import { createElement } from "react";
import { type SimpleIcon, siExpress, siHono, siNestjs, siNextdotjs, siNodedotjs } from "simple-icons";

import { remarkTerminal } from "@/lib/remark-terminal";

const docs = defineDocs({
  dir: "content/docs",
  docs: {
    mdxOptions: applyMdxPreset({ remarkPlugins: (plugins) => [remarkTerminal, ...plugins] }),
    postprocess: { includeProcessedMarkdown: { headingIds: false } },
  },
});

const brand = ({ path }: SimpleIcon) =>
  createElement("svg", { viewBox: "0 0 24 24", fill: "currentColor" }, createElement("path", { d: path }));

const icons: Record<string, React.ReactNode> = {
  introduction: createElement(BookOpen),
  architecture: createElement(Network),
  status: createElement(Activity),
  domains: createElement(Globe),
  nextjs: brand(siNextdotjs),
  nestjs: brand(siNestjs),
  express: brand(siExpress),
  hono: brand(siHono),
  node: brand(siNodedotjs),
};

export const source = loader({
  baseUrl: "/docs",
  source: docs.toFumadocsSource(),
  icon: (name) => (name ? icons[name] : undefined),
});
