import type { NextConfig } from "next";

const config: NextConfig = {
  ...JSON.parse(process.env.NEXTJS_TEST_CONFIG ?? "{}"),
  rewrites: async () => [{ source: "/start", destination: "/" }, { source: "/article/:slug*", destination: "/detail/:slug*" }],
};

export default config;
