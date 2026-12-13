export const dynamicParams = false;

export const generateStaticParams = () => [{ name: "known" }, { name: "sticks & stones" }];

export default async function Closed({ params }: { params: Promise<{ name: string }> }) {
  return <p>Closed {(await params).name}</p>;
}
