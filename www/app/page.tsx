import Link from "next/link";
import type { ReactNode } from "react";

import { CopyCommand } from "@/components/copy-command";
import { DeployTranscript } from "@/components/deploy-transcript";
import { Logo } from "@/components/logo";
import { Newsletter } from "@/components/newsletter";
import { RoadmapColumns } from "@/components/roadmap";
import { readRoadmap } from "@/lib/roadmap";

export const revalidate = 3600;

const github = "https://github.com/ocelhq/ocel";
const container = "mx-auto w-full max-w-[1180px] px-5 md:px-10";

const frameworks = [
  {
    name: "Next.js",
    docs: "/docs/frameworks/nextjs",
    what: "Version 16.2 and later. Caching, streaming, image optimization, proxy.ts and the edge runtime work as they do with next start.",
  },
  {
    name: "Express",
    docs: "/docs/frameworks/express",
    what: "JavaScript or TypeScript, alone or in a monorepo. Keep your app.listen() call, or export the app.",
  },
  {
    name: "NestJS",
    docs: "/docs/frameworks/nestjs",
    what: "Ocel runs your build script and deploys what it compiled. main.ts stays as it is.",
  },
];

const resources = [
  ["Lambda function", "Runs your app. One per app."],
  ["CloudFront distribution", "Serves static files and cached pages. Next.js apps only."],
  ["S3 bucket", "Holds your releases. One per region, shared by your apps."],
  ["IAM role", "Lets the app write its own logs and read its own files."],
  ["Log groups", "Keep what your app prints for 30 days."],
];

function Section({
  title,
  intro,
  fog,
  children,
}: {
  title: string;
  intro: ReactNode;
  fog?: boolean;
  children: ReactNode;
}) {
  return (
    <section className={`border-t-[1.5px] border-rule py-16 md:py-24 ${fog ? "bg-muted" : ""}`}>
      <div className={container}>
        <h2 className="max-w-[20ch] text-[clamp(1.875rem,3.6vw,2.75rem)] leading-[1.06] font-semibold tracking-[-0.03em] text-balance text-foreground">
          {title}
        </h2>
        <p className="mt-4 mb-10 max-w-[56ch] text-[17px] leading-[1.6] text-pretty text-muted-foreground md:mb-12">
          {intro}
        </p>
        {children}
      </div>
    </section>
  );
}

function Code({ children }: { children: ReactNode }) {
  return <code className="font-mono text-[0.9em] text-foreground">{children}</code>;
}

export default async function Home() {
  const roadmap = await readRoadmap();
  return (
    <>
      <header className="sticky top-0 z-10 border-b-[1.5px] border-rule bg-background/85 backdrop-blur-md">
        <nav
          aria-label="Main"
          className={`${container} flex h-14 items-center gap-6 text-[15px] text-muted-foreground`}
        >
          <Link href="/" aria-label="Ocel, home" className="mr-auto">
            <Logo />
          </Link>
          <Link href="/docs" className="hover:text-foreground">
            Docs
          </Link>
          <a href={github} className="hover:text-foreground">
            GitHub
          </a>
        </nav>
      </header>

      <main>
        <section className="relative py-14 md:py-20">
          <div aria-hidden className="paper-grid absolute inset-0" />
          <div className={`${container} relative`}>
            <h1 className="max-w-[15ch] text-[clamp(2.5rem,6.4vw,4.75rem)] leading-[1.02] font-semibold tracking-[-0.04em] text-balance text-foreground">
              Deploy your app to{" "}
              <span className="underline decoration-electric decoration-[5px] underline-offset-[10px] [text-decoration-skip-ink:none]">
                your own AWS
              </span>
              .
            </h1>
            <p className="mt-7 max-w-[54ch] text-[18px] leading-[1.55] text-pretty text-muted-foreground">
              Run one command in a Next.js, Express or NestJS project. Ocel builds the app, puts it on AWS Lambda and
              gives you its URL. There's no config to write, and you pay AWS, not us.
            </p>
            <div className="mt-9 flex flex-col gap-3 sm:flex-row">
              <CopyCommand command="npm install -g @ocel/cli" />
              <Link
                href="/docs"
                className="border-[1.5px] border-foreground bg-foreground px-5 py-3 text-center text-[15px] font-semibold text-background transition-opacity hover:opacity-85"
              >
                Get started
              </Link>
            </div>
            <div className="mt-14">
              <DeployTranscript />
            </div>
            <p className="mt-6 max-w-[62ch] text-[15px] leading-[1.6] text-muted-foreground">
              That's a first Next.js deploy. Most of it is CloudFront starting up, so the ones after it take about a
              minute. An Express app skips CloudFront and takes about 30 seconds the first time.
            </p>
          </div>
        </section>

        <Section
          title="Ocel reads your project"
          intro="It finds the framework from your package.json and your code, then builds the app and checks that it starts. If the new release doesn't start, the old one stays live."
          fog
        >
          <div className="grid gap-5 md:grid-cols-3">
            {frameworks.map(({ name, docs, what }) => (
              <Link
                key={name}
                href={docs}
                className="border-[1.5px] border-rule bg-background p-6 transition-colors hover:bg-card"
              >
                <h3 className="text-[1.375rem] font-semibold tracking-[-0.03em] text-foreground">{name}</h3>
                <p className="mt-2 text-[15px] leading-[1.6] text-pretty text-muted-foreground">{what}</p>
              </Link>
            ))}
          </div>
        </Section>

        <Section
          title="Everything it makes is in your account"
          intro={
            <>
              You can open each piece in the AWS console. <Code>ocel destroy</Code> deletes the app with its URL,
              releases and logs.
            </>
          }
        >
          <dl className="border-b border-border">
            {resources.map(([name, what]) => (
              <div key={name} className="grid gap-x-8 border-t border-border py-4 md:grid-cols-[18rem_1fr]">
                <dt className="font-heading text-[17px] font-semibold text-foreground">{name}</dt>
                <dd className="text-[16px] leading-[1.6] text-muted-foreground">{what}</dd>
              </div>
            ))}
          </dl>
        </Section>

        {roadmap && (
          <Section
            title="What we're building"
            intro="Ocel is in alpha and does a few things. We'd rather get those right than add more, so this list is short and it changes when people tell us what they need."
            fog
          >
            <RoadmapColumns roadmap={roadmap} />
          </Section>
        )}

        <Section
          title="Hear when it changes"
          intro="We'll email you when something on the list ships. Unsubscribe whenever you like."
        >
          <div className="max-w-[30rem]">
            <Newsletter />
          </div>
        </Section>
      </main>

      <footer className="border-t-[1.5px] border-rule">
        <div className={`${container} flex gap-6 py-8 text-[14px] text-muted-foreground`}>
          <Link href="/docs" className="hover:text-foreground">
            Docs
          </Link>
          <a href={github} className="hover:text-foreground">
            GitHub
          </a>
        </div>
      </footer>
    </>
  );
}
