import type { GetStaticPaths, GetStaticProps } from "next";

export const getStaticPaths: GetStaticPaths = async () => ({
  paths: [{ params: { id: "one" } }],
  fallback: "blocking",
});

export const getStaticProps: GetStaticProps = async ({ params }) =>
  params?.id === "none"
    ? { notFound: true, revalidate: 3600 }
    : { props: { id: params?.id, picked: Math.random() }, revalidate: 3600 };

export default function Item({ id, picked }: { id: string; picked: number }) {
  return (
    <p>
      item {id} {picked}
    </p>
  );
}
