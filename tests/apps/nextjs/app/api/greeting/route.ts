export const dynamic = "force-dynamic";

export function GET() {
  return new Response(process.env.GREETING);
}
