{
  const { createRequire } = process.getBuiltinModule("node:module");
  const { createServer } = process.getBuiltinModule("node:http");
  const { Server } = process.getBuiltinModule("node:net");

  globalThis.require = createRequire(import.meta.url);
  globalThis.__filename = import.meta.filename;
  globalThis.__dirname = import.meta.dirname;

  const listen = Server.prototype.listen;
  let serving = false;

  const callbackOf = (args) => args.find((arg) => typeof arg === "function");

  const listenOnAssignedPort = function (...args) {
    Server.prototype.listen = listen;
    serving = true;
    return listen.call(this, process.env.PORT, callbackOf(args));
  };

  const listenOnUnusedPort = function (...args) {
    Server.prototype.listen = listen;
    return listen.call(this, 0, callbackOf(args));
  };

  const unwrapDefault = (value) =>
    value?.default && value.default !== value ? unwrapDefault(value.default) : value;

  const toServer = (exported) => {
    if (exported instanceof Server) return exported;
    if (typeof exported === "function") return createServer(exported);
  };

  Server.prototype.listen = listenOnAssignedPort;

  globalThis.__ocelServe = (module, entrypoint) => {
    if (serving) return;

    const exported = unwrapDefault(module);
    const server = toServer(exported) ?? toServer(exported?.app);
    if (server) {
      listenOnAssignedPort.call(server);
      Server.prototype.listen = listenOnUnusedPort;
      return;
    }

    process.once("exit", () => {
      if (serving) return;
      console.error(
        `${entrypoint} neither called listen() nor exported an app; set "entrypoint" for the app in ocel.json`,
      );
    });
  };
}
