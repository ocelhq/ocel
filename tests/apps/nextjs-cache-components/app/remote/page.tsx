import { cacheTag } from "next/cache";
import { connection } from "next/server";
import { Suspense } from "react";

async function pick() {
  "use cache: remote";
  cacheTag("remote");
  return Math.random();
}

async function Picked() {
  await connection();
  return <p>number {await pick()}</p>;
}

export default function Remote() {
  return (
    <Suspense fallback={<p>waiting</p>}>
      <Picked />
    </Suspense>
  );
}
