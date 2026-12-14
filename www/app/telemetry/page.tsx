import type { Metadata } from "next";

import { container, SiteFooter, SiteHeader } from "@/components/site";

const description = "What the ocel command sends, what it never sends, and how to turn it off.";

export const metadata: Metadata = { title: "Telemetry", description, alternates: { canonical: "/telemetry" } };

const fields = [
  ["command", "Which command ran, deploy or destroy"],
  ["succeeded", "Whether it worked"],
  ["error_code", "The code in brackets after an error, such as build_failed"],
  ["failed_step", "The step that failed, without your app's name"],
  ["duration_ms", "How long it took"],
  ["provider", "Where the app was going, such as aws"],
  ["framework", "The framework Ocel found, such as nextjs"],
  ["version", "The version of Ocel"],
  ["os, arch", "Your operating system and processor type"],
  ["ci", "Whether it ran in CI"],
];

const example = `{
  "event": "command",
  "uuid": "01a2728d-2317-7eb7-8d5c-60c372fafc4a",
  "distinct_id": "fe1ca96e-9982-46ed-b949-68083252768e",
  "timestamp": "2026-12-14T03:16:21.911Z",
  "options": { "process_person_profile": false },
  "properties": {
    "$geoip_disable": true,
    "arch": "arm64",
    "ci": false,
    "command": "deploy",
    "duration_ms": 31200,
    "error_code": "build_failed",
    "failed_step": "npm run build",
    "framework": "nextjs",
    "os": "darwin",
    "provider": "aws",
    "succeeded": false,
    "version": "v0.1.0"
  }
}`;

function CodeBlock({ children }: { children: string }) {
  return (
    <pre className="not-prose my-6 overflow-x-auto border border-border bg-muted p-4 text-[14px] leading-[1.6] text-foreground">
      <code>{children}</code>
    </pre>
  );
}

export default function Telemetry() {
  return (
    <>
      <SiteHeader />
      <main className={`${container} py-14 md:py-20`}>
        <h1 className="text-[clamp(2.25rem,5vw,3.5rem)] leading-[1.05] font-semibold tracking-[-0.04em] text-foreground">
          Telemetry
        </h1>
        <div className="prose mt-6 max-w-[68ch] text-[17px]">
          <p>
            Ocel sends one anonymous event each time <code>ocel deploy</code> or <code>ocel destroy</code> ends. The
            first time, the command says so before it does anything. You can turn it off.
          </p>

          <h2 id="why">Why we collect it</h2>
          <p>
            When a deploy fails, we only hear about it if someone opens an issue. These events tell us how many deploys
            fail, at which step, and which frameworks people try that Ocel can't deploy yet. That decides what we fix
            and build next.
          </p>

          <h2 id="what">What we collect</h2>
          <table>
            <tbody>
              {fields.map(([name, meaning]) => (
                <tr key={name}>
                  <th scope="row" className="font-mono text-[14px] font-normal whitespace-nowrap">
                    {name}
                  </th>
                  <td>{meaning}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p>
            Each event also has the time, an ID of its own, and a random ID made the first time you run Ocel. That ID
            lets us tell ten people deploying once from one person deploying ten times. It's in{" "}
            <code>ocel/install-id</code> in your user config directory, and deleting the file gives you a new one.
          </p>
          <p>This is a whole event:</p>
          <CodeBlock>{example}</CodeBlock>
          <p>To see yours, set this and Ocel prints the event instead of sending it:</p>
          <CodeBlock>OCEL_TELEMETRY=debug ocel deploy -p aws</CodeBlock>

          <h2 id="never">What we never collect</h2>
          <p>
            Error messages, build output, file paths, AWS account IDs, your variables, and the names of your projects
            and apps.
          </p>
          <p>
            We store events in <a href="https://posthog.com">PostHog</a>. It sees your IP address when an event arrives,
            as any server does, and the event tells it not to look up your location.
          </p>

          <h2 id="turn-off">How to turn it off</h2>
          <CodeBlock>export OCEL_TELEMETRY=0</CodeBlock>
          <p>
            Ocel also sends nothing when <code>DO_NOT_TRACK=1</code> is set.
          </p>
        </div>
      </main>
      <SiteFooter />
    </>
  );
}
