import type { Store } from "@ocel-internal/platform";

import { type Request, send } from "./request.ts";

export function bucketStore(bucket: string, region: string, folder: string): Store {
  const ask = (path: string, request: Pick<Request, "method" | "headers" | "body">) => {
    const url = new URL(`https://${bucket}.s3.${region}.amazonaws.com`);
    url.pathname = `${folder}${path}`.split("/").map(encode).join("/");
    return send({ service: "s3", region, url, ...request });
  };
  return {
    async read(path, unless) {
      const answer = await ask(path, { method: "GET", headers: unless ? { "if-none-match": unless.version } : {} });
      if (answer.status === 200) {
        return { body: Buffer.from(await answer.arrayBuffer()), version: answer.headers.get("etag") ?? "" };
      }
      if (answer.status === 304) return "unchanged";
      if (answer.status === 404) return undefined;
      throw new Error(`reading ${path}: ${await explain(answer)}`);
    },
    async write(path, body, replacing) {
      const only: Record<string, string> = replacing?.version
        ? { "if-match": replacing.version }
        : { "if-none-match": "*" };
      const answer = await ask(path, { method: "PUT", headers: replacing ? only : {}, body });
      if (answer.ok) return true;
      const isTaken = [404, 409, 412].includes(answer.status);
      const explained = await explain(answer);
      if (replacing && isTaken) return false;
      throw new Error(`writing ${path}: ${explained}`);
    },
  };
}

const encode = (part: string) =>
  encodeURIComponent(part).replace(/[!'()*]/g, (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`);

export async function explain(answer: Response): Promise<string> {
  const text = await answer.text();
  return `${answer.status} ${/<Message>(.*?)<\/Message>/s.exec(text)?.[1] ?? text.slice(0, 200)}`;
}
