import { setTimeout } from "node:timers/promises";
import { cacheTag } from "next/cache";

async function number() {
  "use cache";
  cacheTag("route");
  await setTimeout(200);
  return Math.random();
}

export async function GET() {
  return new Response(`number ${await number()} number ${await number()}`);
}
