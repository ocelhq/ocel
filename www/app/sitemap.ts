import type { MetadataRoute } from "next";

import { siteUrl } from "@/lib/site";
import { source } from "@/lib/source";

export default function sitemap(): MetadataRoute.Sitemap {
  const pages = ["/", "/about", "/telemetry", ...source.getPages().map((page) => page.url)];
  return pages.map((path) => ({ url: siteUrl + (path === "/" ? "" : path) }));
}
