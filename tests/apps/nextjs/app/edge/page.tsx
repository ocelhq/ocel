export const runtime = "edge";
export const dynamic = "force-dynamic";

export default async function Edge({ searchParams }: { searchParams: Promise<{ name?: string }> }) {
  return <p>edge {(await searchParams).name}</p>;
}
