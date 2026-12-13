import { cacheTag } from "next/cache";

export default async function Kept() {
  "use cache";
  cacheTag("kept");
  return <p>number {Math.random()}</p>;
}
