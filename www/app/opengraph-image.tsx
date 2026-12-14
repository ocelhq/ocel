import { ImageResponse } from "next/og";

export const alt = "Ocel: deploy your app to your own AWS";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

const cutRing = "M66.94 2.96 A50 50 0 1 0 98.62 38.33 L72.36 44.63 A23 23 0 1 1 57.79 28.36 Z";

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
        background: "#16181a",
        color: "#f2f1ec",
      }}
    >
      <div style={{ display: "flex", alignItems: "center", gap: 20, fontSize: 52 }}>
        <svg width="56" height="56" viewBox="0 0 100 100" aria-hidden="true">
          <path fill="#4d68ff" d={cutRing} />
        </svg>
        ocel
      </div>
      <div style={{ display: "flex", flexDirection: "column", gap: 24 }}>
        <div style={{ fontSize: 84, lineHeight: 1.05, letterSpacing: -3, maxWidth: 720 }}>
          Deploy your app to your own AWS.
        </div>
        <div style={{ fontSize: 34, color: "#9aa0a8" }}>One command for Next.js, Express and NestJS.</div>
      </div>
    </div>,
    size,
  );
}
