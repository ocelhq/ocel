import { ImageResponse } from "next/og";

import { wordmark } from "@/components/logo";

export const alt = "Ocel: deploy your app to your own AWS";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

export default function Image() {
  return new ImageResponse(
    <div
      style={{
        width: "100%",
        height: "100%",
        display: "flex",
        flexDirection: "column",
        justifyContent: "space-between",
        padding: 80,
        background: "#000",
        color: "#fff",
      }}
    >
      <svg width="168" height="64" viewBox={wordmark.viewBox} aria-hidden="true">
        <path fill="#fff" d={wordmark.path} />
      </svg>
      <div style={{ display: "flex", flexDirection: "column", gap: 24 }}>
        <div style={{ fontSize: 84, lineHeight: 1.05, letterSpacing: -3, maxWidth: 720 }}>
          Deploy your app to your own AWS.
        </div>
        <div style={{ fontSize: 34, color: "#a3a3a3" }}>One command for Next.js and Node.js servers.</div>
      </div>
    </div>,
    size,
  );
}
