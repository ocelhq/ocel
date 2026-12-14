import { DocsLayout } from "fumadocs-ui/layouts/docs";
import type { ReactNode } from "react";

import { Logo } from "@/components/logo";
import { source } from "@/lib/source";

export default function Layout({ children }: { children: ReactNode }) {
  return (
    <DocsLayout tree={source.getPageTree()} nav={{ title: <Logo /> }} githubUrl="https://github.com/ocelhq/ocel">
      {children}
    </DocsLayout>
  );
}
