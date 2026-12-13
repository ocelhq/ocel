export default async function Docs({ params }: { params: Promise<{ path?: string[] }> }) {
  return <p>docs {JSON.stringify((await params).path ?? [])}</p>;
}
