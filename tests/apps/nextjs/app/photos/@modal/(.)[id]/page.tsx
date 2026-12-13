export default async function PhotoModal({ params }: { params: Promise<{ id: string }> }) {
  return <p>photo modal {(await params).id}</p>;
}
