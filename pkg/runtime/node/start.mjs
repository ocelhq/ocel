import { createServer } from "node:http";
import { Server } from "node:net";
import { resolve } from "node:path";
import process from "node:process";
import { Readable } from "node:stream";
import { pipeline } from "node:stream/promises";
import { pathToFileURL } from "node:url";

const SLOW_START_MS = 8_000;

const callbackOf = (args) => args.find((arg) => typeof arg === "function");

const unwrapDefault = (value) => (value?.default && value.default !== value ? unwrapDefault(value.default) : value);

const toRequest = (incoming, signal) => {
  const headers = new Headers();
  for (let i = 0; i < incoming.rawHeaders.length; i += 2)
    headers.append(incoming.rawHeaders[i], incoming.rawHeaders[i + 1]);
  const protocol = headers.get("x-forwarded-proto") ?? "http";
  const hasBody = incoming.method !== "GET" && incoming.method !== "HEAD";
  return new Request(`${protocol}://${headers.get("host") ?? "localhost"}${incoming.url}`, {
    method: incoming.method,
    headers,
    signal,
    body: hasBody ? Readable.toWeb(incoming) : undefined,
    duplex: "half",
  });
};

const answerWith = (app) => async (incoming, outgoing) => {
  const abort = new AbortController();
  outgoing.once("close", () => outgoing.writableFinished || abort.abort());
  try {
    const response = await app.fetch(toRequest(incoming, abort.signal));
    const cookies = response.headers.getSetCookie();
    outgoing.statusCode = response.status;
    for (const [name, value] of response.headers) if (name !== "set-cookie") outgoing.setHeader(name, value);
    if (cookies.length > 0) outgoing.setHeader("set-cookie", cookies);
    if (!response.body) return outgoing.end();
    outgoing.flushHeaders();
    await pipeline(Readable.fromWeb(response.body), outgoing);
  } catch (error) {
    if (abort.signal.aborted) return;
    console.error(error);
    if (outgoing.headersSent) return outgoing.destroy();
    outgoing.statusCode = 500;
    outgoing.end("Internal Server Error");
  }
};

const listenWhenReady = async (fastify) => {
  await fastify.ready();
  fastify.server.listen();
};

const findListen = (app) => {
  if (app instanceof Server) return () => app.listen();
  if (typeof app === "function") return () => createServer(app).listen();
  if (typeof app?.fetch === "function") return () => createServer(answerWith(app)).listen();
  if (typeof app?.ready === "function" && app.server instanceof Server) return () => listenWhenReady(app);
  if (typeof app?.listen === "function") return (address) => app.listen(address);
};

const load = async (file) => {
  try {
    return await import(pathToFileURL(file));
  } catch (error) {
    console.error(error);
    process.exit(1);
  }
};

export async function start({ root, entrypoint, workingDirectory, address }) {
  const separator = address.lastIndexOf(":");
  const host = address.slice(0, separator);
  const port = Number(address.slice(separator + 1));

  const listen = Server.prototype.listen;
  let serving;
  let exportedListen;

  const listenOnAddress = function (...args) {
    Server.prototype.listen = exportedListen ? listenAgain : listen;
    serving = this;
    return listen.call(this, port, host, callbackOf(args));
  };

  const listenAgain = function (...args) {
    if (this !== serving) {
      Server.prototype.listen = listen;
      return listen.call(this, 0, "127.0.0.1", callbackOf(args));
    }
    const callback = callbackOf(args);
    if (callback) this.once("listening", callback);
    if (this.listening) process.nextTick(() => this.emit("listening"));
    return this;
  };

  const explainSilence = () => {
    if (serving) return;
    console.error(`${entrypoint} neither called listen() nor exported an app`);
  };

  const file = resolve(root, entrypoint);
  process.argv[1] = file;
  process.env.PORT = String(port);
  process.chdir(resolve(root, workingDirectory));
  process.once("exit", (code) => code === 0 && explainSilence());
  setTimeout(explainSilence, SLOW_START_MS).unref();

  Server.prototype.listen = listenOnAddress;
  const exported = unwrapDefault(await load(file));
  if (serving) return;

  exportedListen = findListen(exported) ?? findListen(exported?.app);
  await exportedListen?.({ port, host });
}
