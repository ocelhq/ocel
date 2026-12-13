import { unstable_cache } from "next/cache";

const pick = unstable_cache(async () => Math.random(), ["tagged"], { tags: ["tagged"] });

export default async function Tagged() {
  return <p>number {await pick()}</p>;
}
