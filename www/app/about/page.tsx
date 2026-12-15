import type { Metadata } from "next";

import { Signature } from "@/components/signature";
import { container, github, Kenya, SiteFooter, SiteHeader } from "@/components/site";

export const metadata: Metadata = {
  title: "About",
  description: "Why Ocel exists, where it's going, and who's building it.",
};

export default function About() {
  return (
    <>
      <SiteHeader />
      <main className={`${container} py-14 md:py-20`}>
        <h1 className="font-heading text-[clamp(1.25rem,6.6vw,3.5rem)] leading-[1.05] font-semibold tracking-[-0.04em] text-fd-foreground">
          Your own cloud,
          <br />
          as easy as someone else's
        </h1>
        <p className="mt-7 max-w-[46rem] text-[19px] leading-[1.55] text-pretty text-fd-muted-foreground">
          Ocel is on a mission to give every team the cloud experience they love, in the cloud they own. It's built with
          lots of love from <Kenya />
        </p>
        <div className="prose mt-8 max-w-[62ch] text-[17px] prose-headings:font-heading">
          <p>
            If, like me, you've worked at a startup or built your own, you know it means shipping as fast as you can.
            This may even sound familiar:
          </p>
          <ol>
            <li>You start on Vercel or Railway, and you're live in minutes.</li>
            <li>Over time you need more control, but it's behind a pricier plan or an add-on.</li>
            <li>Your team grows, and every new member adds to a bill that gets harder to justify.</li>
            <li>
              So you move to AWS and save over $500 a month. But you spend your time building and maintaining a
              deployment platform on top of SST, Pulumi or Terraform.
            </li>
          </ol>
          <p>You left Vercel, and ended up building your own.</p>
          <p>You should be able to get the experience of Vercel or Railway without ever leaving AWS.</p>
          <p>That's why I'm building Ocel.</p>
          <div className="not-prose mt-6 text-fd-foreground">
            <p>— Victor</p>
            <Signature className="mt-4 h-8 -rotate-8" />
          </div>

          <h2 id="next">Deploying is just the beginning</h2>
          <p>
            Once your app is live, you want to know how it's doing, what it costs and what people do with it. Most
            platforms ask you to hand over your code, your logs and your data before they're of any use.
          </p>
          <p>
            I don't think you should have to. Good tools should come to your cloud, not vice versa. Ocel is starting
            with deploying, because everything else builds on knowing what's running and why. The promise remains:
          </p>

          <ul>
            <li>It just works.</li>
            <li>It runs in your own account.</li>
            <li>Your apps keep running if you stop using it.</li>
          </ul>

          <h2 id="who">Who's behind it</h2>
          <p>
            I'm Victor, and it's just me for now. If something breaks, <a href={`${github}/issues`}>open an issue</a>.
            If any of this sounds like your team, <a href="mailto:ndaba@ocelhq.com">let's talk</a>!
          </p>
        </div>
      </main>
      <SiteFooter />
    </>
  );
}
