import { useRouter } from "next/router";

export default function Detail() {
  return <pre>{JSON.stringify(useRouter().query)}</pre>;
}
