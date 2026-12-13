import { Suspense } from "react";

export const generateStaticParams = () => [{ id: "one" }, { id: "known" }];

async function Item({ params }: { params: Promise<{ id: string }> }) {
  return <p>item {(await params).id}</p>;
}

export default function Page({ params }: { params: Promise<{ id: string }> }) {
  return (
    <main>
      <h1>items</h1>
      <Suspense fallback={<p>waiting</p>}>
        <Item params={params} />
      </Suspense>
    </main>
  );
}
