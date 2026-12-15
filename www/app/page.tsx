import Link from "next/link";
import type { ReactNode } from "react";

import { DeployTranscript } from "@/components/deploy-transcript";
import { Features } from "@/components/features";
import { Install } from "@/components/install";
import { Newsletter } from "@/components/newsletter";
import { Roadmap } from "@/components/roadmap";
import { container, SiteFooter, SiteHeader } from "@/components/site";
import { readRoadmap } from "@/lib/roadmap";

function Section({
  title,
  intro,
  children,
  id,
  continued,
}: {
  id?: string;
  title: string;
  intro: ReactNode;
  children: ReactNode;
  continued?: boolean;
}) {
  return (
    <section
      id={id}
      className={`scroll-mt-14 ${continued ? "pb-16 md:pb-24" : "border-t border-fd-border py-16 md:py-24"}`}
    >
      <div className={container}>
        <h2 className="font-heading max-w-[20ch] text-[clamp(1.875rem,3.6vw,2.75rem)] leading-[1.06] font-semibold tracking-[-0.03em] text-balance text-fd-foreground">
          {title}
        </h2>
        <p className="mt-4 mb-10 max-w-[56ch] text-[17px] leading-[1.6] text-pretty text-fd-muted-foreground md:mb-12">
          {intro}
        </p>
        {children}
      </div>
    </section>
  );
}

export default async function Home() {
  const roadmap = await readRoadmap();
  return (
    <>
      <SiteHeader />

      <main>
        <section className="relative py-14 md:py-20">
          <div aria-hidden className="paper-grid absolute inset-0" />
          <div className={`${container} relative`}>
            <h1 className="font-heading max-w-[15ch] text-[clamp(2.5rem,6.4vw,4.75rem)] leading-[1.02] font-semibold tracking-[-0.04em] text-balance text-fd-foreground">
              Deploy your app to your own AWS.
            </h1>
            <p className="mt-7 max-w-[54ch] text-[18px] leading-[1.55] text-pretty text-fd-muted-foreground">
              One command, zero config, and your app is live in your own AWS account.
            </p>
            <div className="mt-9 max-w-[34rem]">
              <Install />
            </div>
            <Link
              href="/docs"
              className="mt-5 inline-block border border-fd-foreground bg-fd-foreground px-5 py-3 text-[15px] font-semibold text-fd-background transition-opacity hover:opacity-85"
            >
              Get started
            </Link>
            <div className="mt-14">
              <DeployTranscript />
            </div>
            <p className="mt-6 text-[15px] leading-[1.6] text-fd-muted-foreground">
              A first Next.js deploy. Later ones take about a minute, and a Node.js server about 30 seconds.
            </p>
          </div>
        </section>

        <Section
          title="It just works!"
          intro="There's no adapter to install and nothing to add to your framework's config."
        >
          <Features />
        </Section>

        {roadmap && (
          <Section
            id="roadmap"
            title="More to come"
            intro="Ocel is in alpha. This is what's done, and what we're building."
          >
            <Roadmap columns={roadmap} />
          </Section>
        )}

        <Section
          continued={roadmap !== undefined}
          title="Hear when it ships"
          intro="We'll email you when something on the roadmap ships. Unsubscribe whenever you like."
        >
          <div className="max-w-[30rem]">
            <Newsletter />
          </div>
        </Section>
      </main>

      <SiteFooter />
    </>
  );
}
