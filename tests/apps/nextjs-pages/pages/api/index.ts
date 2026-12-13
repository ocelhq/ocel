import type { NextApiRequest, NextApiResponse } from "next";

export default function handler(_req: NextApiRequest, res: NextApiResponse) {
  res.setHeader("set-cookie", "route=was here");
  res.json({ served: "the api front route" });
}
