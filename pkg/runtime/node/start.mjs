import { createServer } from "node:http";
import { Server } from "node:net";
import { resolve } from "node:path";
import process from "node:process";
import { pathToFileURL } from "node:url";

const SLOW_START_MS = 8_000;

const callbackOf = (args) => args.find((arg) => typeof arg === "function");

const unwrapDefault = (value) =>
  value?.default && value.default !== value ? unwrapDefault(value.default) : value;

const toServer = (exported) => {
  if (exported instanceof Server) return exported;
  if (typeof exported === "function") return createServer(exported);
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
  let serving = false;

  const listenOnAddress = function (...args) {
    Server.prototype.listen = listen;
    serving = true;
    return listen.call(this, port, host, callbackOf(args));
  };

  const listenOnUnusedPort = function (...args) {
    Server.prototype.listen = listen;
    return listen.call(this, 0, "127.0.0.1", callbackOf(args));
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

  const server = toServer(exported) ?? toServer(exported?.app);
  if (server) {
    listenOnAddress.call(server);
    Server.prototype.listen = listenOnUnusedPort;
  }
}
