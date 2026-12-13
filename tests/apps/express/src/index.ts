import { setTimeout as wait } from "node:timers/promises";

import express from "express";

import { message } from "./message";

const app = express();

app.get("/", (_request, response) => {
  response.send(message);
});
app.get("/echo/*path", (request, response) => {
  response.send(request.originalUrl);
});
app.post("/length", express.raw({ limit: "5mb" }), (request, response) => {
  response.send(String(request.body.length));
});
app.get("/cookies", (_request, response) => {
  response.cookie("a", "1").cookie("b", "2").status(204).end();
});
app.get("/stream", async (_request, response) => {
  response.write("first\n");
  await wait(1500);
  response.end("second\n");
});

app.listen(Number(process.env.PORT ?? 3000));
