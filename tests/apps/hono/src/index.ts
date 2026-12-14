import { setTimeout as wait } from "node:timers/promises";

import { Hono } from "hono";
import { setCookie } from "hono/cookie";
import { streamText } from "hono/streaming";

import { message } from "./message";

const app = new Hono();

app.get("/", (context) => context.text(message));
app.get("/echo/*", (context) => {
  const { origin } = new URL(context.req.url);
  return context.text(context.req.url.slice(origin.length));
});
app.post("/length", async (context) => context.text(String((await context.req.arrayBuffer()).byteLength)));
app.get("/cookies", (context) => {
  setCookie(context, "a", "1");
  setCookie(context, "b", "2");
  return context.body(null, 204);
});
app.get("/stream", (context) =>
  streamText(context, async (stream) => {
    await stream.write("first\n");
    await wait(1500);
    await stream.write("second\n");
  }),
);

export default app;
