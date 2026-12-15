import { isMarkdownPreferred } from "fumadocs-core/negotiation";
import { type NextRequest, NextResponse } from "next/server";

export function proxy(request: NextRequest) {
  if (!isMarkdownPreferred(request)) return NextResponse.next();
  return NextResponse.rewrite(new URL(`/llms.mdx${request.nextUrl.pathname}`, request.nextUrl));
}

export const config = { matcher: ["/docs", "/docs/:path*"] };
