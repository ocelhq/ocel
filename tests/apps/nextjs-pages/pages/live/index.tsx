import type { GetServerSideProps } from "next";

export const getServerSideProps: GetServerSideProps = async ({ query, resolvedUrl }) => ({
  props: { query, resolvedUrl },
});

export default function Live(props: object) {
  return <pre>{JSON.stringify(props)}</pre>;
}
