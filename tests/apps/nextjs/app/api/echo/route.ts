import type { NextRequest } from "next/server";

async function echo(request: NextRequest) {
  return Response.json({
    method: request.method,
    path: request.nextUrl.pathname,
    search: request.nextUrl.search,
    fromProxy: request.headers.get("x-from-proxy"),
    proxySawBytes: request.headers.get("x-body-length"),
    bytes: (await request.arrayBuffer()).byteLength,
  });
}

export { echo as DELETE, echo as GET, echo as POST, echo as PUT };
