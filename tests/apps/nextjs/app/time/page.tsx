import { headers } from "next/headers";

export default async function Time({ searchParams }: { searchParams: Promise<Record<string, string>> }) {
  const fromProxy = (await headers()).get("x-from-proxy");
  return (
    <pre>
      {JSON.stringify(await searchParams)} {fromProxy}
    </pre>
  );
}
