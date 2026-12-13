import type { NextConfig } from "next";

const own = require.resolve("./cache-handler.mjs");

const config: NextConfig = {
  cacheComponents: true,
  cacheHandlers: process.env.CACHE_HANDLER_DIR ? { default: own, remote: own } : undefined,
};

export default config;
