export default async function Photo({ params }: { params: Promise<{ id: string }> }) {
  return <p>photo page {(await params).id}</p>;
}
