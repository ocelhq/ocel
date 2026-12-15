import { createMDX } from "fumadocs-mdx/next";

export default createMDX()({
  redirects: async () => [{ source: "/docs/telemetry", destination: "/telemetry", permanent: true }],
  rewrites: async () => [
    { source: "/docs.md", destination: "/llms.mdx/docs" },
    { source: "/docs/:path*.md", destination: "/llms.mdx/docs/:path*" },
  ],
});
