import { DocsLayout } from "fumadocs-ui/layouts/docs";
import type { ReactNode } from "react";

import { DocsFooter } from "@/components/docs-footer";
import { Logo } from "@/components/logo";
import { source } from "@/lib/source";

export default function Layout({ children }: { children: ReactNode }) {
  return (
    <DocsLayout
      tree={source.getPageTree()}
      nav={{ title: <Logo /> }}
      sidebar={{ collapsible: false, footer: <DocsFooter /> }}
      themeSwitch={{ enabled: false }}
    >
      {children}
    </DocsLayout>
  );
}
