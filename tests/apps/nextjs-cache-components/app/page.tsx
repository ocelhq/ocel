import { connection } from "next/server";
import { Suspense } from "react";

async function Visit() {
  await connection();
  return <p>on request</p>;
}

export default function Home() {
  return (
    <main>
      <h1>prerendered</h1>
      <Suspense fallback={<p>waiting</p>}>
        <Visit />
      </Suspense>
    </main>
  );
}
