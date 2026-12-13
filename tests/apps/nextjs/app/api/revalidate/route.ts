import { revalidatePath, revalidateTag } from "next/cache";
import type { NextRequest } from "next/server";

export function POST({ nextUrl }: NextRequest) {
  const tag = nextUrl.searchParams.get("tag");
  const path = nextUrl.searchParams.get("path");
  if (tag) revalidateTag(tag, { expire: 0 });
  if (path) revalidatePath(path);
  return Response.json({ tag, path });
}
