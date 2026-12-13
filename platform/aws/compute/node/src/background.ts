import { createServer, type Server } from "node:http";

export function trackWork(socket: string): { waitUntil(work: Promise<unknown>): void; server: Server } {
  const working = new Set<Promise<unknown>>();
  const server = createServer(async (_, res) => {
    while (working.size > 0) await Promise.allSettled(working);
    res.end();
  });
  server.listen(socket).unref();
  return {
    waitUntil(work) {
      working.add(work);
      const done = () => working.delete(work);
      work.then(done, done);
    },
    server,
  };
}
