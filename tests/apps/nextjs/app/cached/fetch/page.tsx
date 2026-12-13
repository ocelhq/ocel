export const dynamic = "force-dynamic";

export default async function Fetched() {
  const picked = await fetch(`${process.env.ELSEWHERE}/count`, { next: { tags: ["fetched"], revalidate: 3600 } });
  return <p>{await picked.text()}</p>;
}
