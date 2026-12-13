import { after } from "next/server";

import { wait } from "../../../lib/work";

let finished = 0;

export const dynamic = "force-dynamic";

export function GET() {
  after(async () => {
    await wait(300);
    finished += 1;
  });
  return Response.json({ finished });
}
