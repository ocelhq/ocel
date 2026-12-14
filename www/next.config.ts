import { createMDX } from "fumadocs-mdx/next";

export default createMDX()({
  redirects: async () => [{ source: "/docs/telemetry", destination: "/telemetry", permanent: true }],
});
