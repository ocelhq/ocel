import { ImageResponse } from "next/og";

export const dynamic = "force-dynamic";

export const GET = () =>
  new ImageResponse(<div style={{ display: "flex", background: "#fff", fontSize: 40 }}>ocel</div>, {
    width: 200,
    height: 100,
  });
