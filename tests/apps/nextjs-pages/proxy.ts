import { type NextRequest, NextResponse } from "next/server";

export function proxy({ nextUrl }: NextRequest) {
  const response = NextResponse.next({ headers: { "x-proxy-saw": nextUrl.pathname } });
  response.cookies.set("proxy", "was here");
  return response;
}
