import { connection } from "next/server";
import { Suspense } from "react";

import { wait } from "../../lib/work";

async function Slow() {
  await connection();
  await wait(1000);
  return <p>slow part</p>;
}

export default function Stream() {
  return (
    <Suspense fallback={<p>waiting</p>}>
      <Slow />
    </Suspense>
  );
}
