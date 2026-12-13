import { type NextRequest, NextResponse } from "next/server";

export const config = { matcher: [{ source: "/items/:id", has: [{ type: "header", key: "x-swap" }] }] };

export const proxy = (request: NextRequest) =>
  NextResponse.rewrite(new URL(`/items/${request.headers.get("x-swap")}`, request.url));
