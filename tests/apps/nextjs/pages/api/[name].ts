import type { NextApiRequest, NextApiResponse } from "next";

export default async function handler(req: NextApiRequest, res: NextApiResponse) {
  if (req.query.revalidate) await res.revalidate(String(req.query.revalidate));
  res.json({ query: req.query, body: req.body, url: req.url });
}
