import { redirect } from "next/navigation";

export default async function Redirects({ searchParams }: { searchParams: Promise<{ to?: string }> }) {
  redirect((await searchParams).to ?? "/");
}
