import { cacheTag } from "next/cache";
import { connection } from "next/server";
import { Suspense } from "react";

async function pick() {
  "use cache";
  cacheTag("memory");
  return Math.random();
}

async function Picked() {
  await connection();
  return <p>number {await pick()}</p>;
}

export default function Memory() {
  return (
    <Suspense fallback={<p>waiting</p>}>
      <Picked />
    </Suspense>
  );
}
