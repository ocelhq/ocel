import type { NextConfig } from "next";

const config: NextConfig = {
  ...JSON.parse(process.env.NEXTJS_TEST_CONFIG ?? "{}"),
  async headers() {
    return [
      { source: "/blog/:slug", headers: [{ key: "x-from-config", value: "blog :slug" }] },
      { source: "/robots.txt", headers: [{ key: "x-robots", value: "yes" }] },
      { source: "/slashed/:slug/", headers: [{ key: "x-slashed", value: "yes" }] },
    ];
  },
  async redirects() {
    return [
      { source: "/old-blog/:slug", destination: "/blog/:slug", permanent: true },
      { source: "/old-photo.png", destination: "/photo.png", permanent: true },
      { source: "/old-slashed/:slug/", destination: "/blog/:slug/", permanent: true },
      { source: "/temporary", destination: "/time?moved=1", permanent: false },
      {
        source: "/only-for-cookie",
        has: [{ type: "cookie", key: "beta", value: "(?<which>.*)" }],
        destination: "/blog/:which",
        permanent: false,
      },
    ];
  },
  async rewrites() {
    return {
      beforeFiles: [{ source: "/robots-alias", destination: "/robots.txt" }],
      afterFiles: [
        { source: "/shut/:name", destination: "/closed/:name/" },
        { source: "/slashed/:slug/", destination: "/blog/:slug/" },
        { source: "/articles/:slug", destination: "/blog/:slug?from=articles" }],
      fallback: [{ source: "/elsewhere/:path*", destination: `${process.env.ELSEWHERE ?? "http://127.0.0.1:1"}/:path*` }],
    };
  },
};

export default config;
