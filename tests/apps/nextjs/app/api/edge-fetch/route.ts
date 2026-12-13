export const runtime = "edge";
export const dynamic = "force-dynamic";

export async function GET() {
  const picked = await fetch(`${process.env.ELSEWHERE}/count?edge`, { next: { tags: ["fetched"], revalidate: 3600 } });
  return new Response(await picked.text());
}
