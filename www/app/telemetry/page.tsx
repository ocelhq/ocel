import type { Metadata } from "next";

import { container, SiteFooter, SiteHeader } from "@/components/site";

const description = "What the ocel command sends, what it never sends, and how to turn it off.";

export const metadata: Metadata = { title: "Telemetry", description, alternates: { canonical: "/telemetry" } };

const commandFields = [
  {
    name: "command",
    meaning: "Which command ran, such as deploy",
  },
  {
    name: "flags",
    meaning: "The names of the flags you passed, without their values",
  },
  {
    name: "exit_code",
    meaning: "The exit code",
  },
  {
    name: "duration_ms",
    meaning: "How long it took",
  },
  {
    name: "tty",
    meaning: "Whether the output went to a terminal",
  },
  {
    name: "panic_function",
    meaning: "If Ocel crashed, the function in Ocel's own code where it did",
  },
];

const sharedFields = [
  {
    name: "error_code",
    meaning: "The code in brackets after an error, such as build_failed",
  },
  {
    name: "failed_step",
    meaning: "The step that failed, such as npm run build, without your app's name",
  },
  {
    name: "provider",
    meaning: "Where the app was going, such as aws",
  },
];

const deployFields = [
  {
    name: "success",
    meaning: "Whether it worked",
  },
  {
    name: "project_id",
    meaning: "A hash of the project's name, made with a key that stays on your machine, so we can't read the name",
  },
  {
    name: "app_count",
    meaning: "How many apps the project has",
  },
  {
    name: "frameworks",
    meaning: "The frameworks Ocel found, such as nextjs",
  },
  {
    name: "framework_versions",
    meaning: "The versions installed, such as nextjs@16.2.1",
  },
  {
    name: "runtime_versions",
    meaning: "The Node.js version the project asks for, such as node@24",
  },
  {
    name: "phase_ms",
    meaning: "How long building, releasing and promoting took",
  },
  {
    name: "resources_created",
    meaning: "How many of each AWS resource type were created",
  },
  {
    name: "resources_deleted",
    meaning: "How many of each were deleted",
  },
  {
    name: "first_deploy",
    meaning: "Whether it was the first one from this machine",
  },
];

const everyEventFields = [
  {
    name: "cli_version",
    meaning: "The version of Ocel",
  },
  {
    name: "os",
    meaning: "Your operating system",
  },
  {
    name: "arch",
    meaning: "Your processor type",
  },
  {
    name: "ci",
    meaning: "The CI system it ran in, such as github-actions",
  },
  {
    name: "agent",
    meaning: "The coding agent that ran it, such as claude-code",
  },
  {
    name: "install_method",
    meaning: "Whether you installed Ocel with npm",
  },
  {
    name: "$geoip_disable",
    meaning: "Always true. It tells PostHog not to look up your location",
  },
];

const example = `{
  "event": "command_completed",
  "uuid": "01a2728d-2317-7eb7-8d5c-60c372fafc4a",
  "distinct_id": "fe1ca96e-9982-46ed-b949-68083252768e",
  "timestamp": "2026-12-14T03:16:21.911Z",
  "options": { "process_person_profile": false },
  "properties": {
    "$geoip_disable": true,
    "agent": "",
    "arch": "arm64",
    "ci": "",
    "cli_version": "v0.1.0",
    "command": "deploy",
    "duration_ms": 31200,
    "error_code": "build_failed",
    "exit_code": 1,
    "failed_step": "npm run build",
    "flags": ["provider"],
    "install_method": "npm",
    "os": "darwin",
    "panic_function": "",
    "provider": "aws",
    "tty": true
  }
}`;

function Fields({ fields }: { fields: { name: string; meaning: string }[] }) {
  return (
    <table>
      <tbody>
        {fields.map(({ name, meaning }) => (
          <tr key={name}>
            <th scope="row" className="font-mono text-[14px] font-normal whitespace-nowrap">
              {name}
            </th>
            <td>{meaning}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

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
            Ocel sends an anonymous event each time a command ends, and one more when that command is{" "}
            <code>ocel deploy</code>. The first time, it says so before it does anything. You can turn it off.
          </p>

          <h2 id="why">Why we collect it</h2>
          <p>
            When a deploy fails, we only hear about it if someone opens an issue. These events tell us how many deploys
            fail, at which step, and which frameworks people try that Ocel can't deploy yet. That decides what we fix
            and build next.
          </p>

          <h2 id="what">What we collect</h2>
          <p>For every command:</p>
          <Fields fields={[...commandFields, ...sharedFields]} />
          <p>For each deploy, the last three of those again, and:</p>
          <Fields fields={deployFields} />
          <p>With both:</p>
          <Fields fields={everyEventFields} />
          <p>
            Each event also has the time, an ID of its own, and a random ID made the first time you run Ocel. That ID
            lets us tell ten people deploying once from one person deploying ten times. It's in{" "}
            <code>ocel/settings.json</code> in your user config directory, and deleting the file gives you a new one.
          </p>
          <p>This is a whole event:</p>
          <CodeBlock>{example}</CodeBlock>
          <p>To see yours, set this and Ocel prints the events instead of sending them:</p>
          <CodeBlock>OCEL_TELEMETRY=debug ocel deploy -p aws</CodeBlock>

          <h2 id="never">What we never collect</h2>
          <p>
            Error messages, build output, file paths, AWS account IDs, your variables, and the names of your projects
            and apps.
          </p>
          <p>
            Ocel keeps events on your machine until it can send them, up to 1 MB, in your user cache directory. We store
            them in <a href="https://posthog.com">PostHog</a>. It sees your IP address when an event arrives, as any
            server does, and each event tells it not to look up your location.
          </p>

          <h2 id="turn-off">How to turn it off</h2>
          <CodeBlock>export OCEL_TELEMETRY=0</CodeBlock>
        </div>
      </main>
      <SiteFooter />
    </>
  );
}
