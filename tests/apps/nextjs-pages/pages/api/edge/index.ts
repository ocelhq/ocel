import type { NextRequest } from "next/server";

export const config = { runtime: "edge" };

export default async ({ nextUrl, method, body }: NextRequest) =>
  Response.json({ method, basePath: nextUrl.basePath, path: nextUrl.pathname, body: await new Response(body).text() });
