import { revalidatePath, revalidateTag } from "next/cache";
import type { NextRequest } from "next/server";

export function POST({ nextUrl: { searchParams } }: NextRequest) {
  const tag = searchParams.get("tag");
  const path = searchParams.get("path");
  if (tag) revalidateTag(tag, searchParams.has("later") ? "max" : { expire: 0 });
  if (path) revalidatePath(path);
  return Response.json({ tag, path });
}
