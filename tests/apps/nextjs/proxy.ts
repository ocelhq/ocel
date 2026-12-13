import { type NextRequest, NextResponse } from "next/server";

export const config = {
  matcher: [
    "/proxied/:path*",
    "/time",
    "/legacy/:path*",
    "/api/echo",
    { source: "/blog/:slug", has: [{ type: "header", key: "x-ask-proxy" }] },
  ],
};

export async function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;
  if (pathname === "/proxied/answer") return Response.json({ from: "proxy" }, { status: 418 });
  if (pathname === "/proxied/redirect") return NextResponse.redirect(new URL("/blog/hello", request.url));
  if (pathname === "/proxied/rewrite") return NextResponse.rewrite(new URL("/time?rewritten=1", request.url));
  if (pathname.startsWith("/proxied/item")) {
    const item = request.nextUrl.clone();
    item.pathname = "/legacy/one";
    item.searchParams.set("from", "proxy");
    return NextResponse.rewrite(item);
  }
  if (pathname.startsWith("/proxied/to/")) {
    const target = request.nextUrl.clone();
    target.pathname = pathname.slice("/proxied/to".length);
    return NextResponse.rewrite(target);
  }
  if (pathname === "/proxied/broken") throw new Error("the proxy broke on purpose");

  const headers = new Headers(request.headers);
  headers.set("x-from-proxy", "request");
  if (pathname === "/api/echo" && request.method === "POST") {
    headers.set("x-body-length", String((await request.text()).length));
  }
  const response = NextResponse.next({ request: { headers } });
  response.headers.set("x-from-proxy", "response");
  response.headers.set("x-proxy-saw", `${pathname} ${new URL(request.url).pathname}`);
  response.cookies.set("proxy", "was here");
  return response;
}
