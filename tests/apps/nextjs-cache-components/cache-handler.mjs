import { createHash } from "node:crypto";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";

const read = async (name) => {
  try {
    return JSON.parse(await readFile(join(process.env.CACHE_HANDLER_DIR, name), "utf8"));
  } catch {
    return undefined;
  }
};

const write = async (name, value) => {
  await mkdir(process.env.CACHE_HANDLER_DIR, { recursive: true });
  await writeFile(join(process.env.CACHE_HANDLER_DIR, name), JSON.stringify(value));
};

const nameOf = (key) => `${createHash("sha256").update(key).digest("hex")}.json`;

const clearedAt = async (tags) => {
  const cleared = (await read("tags.json")) ?? {};
  return Math.max(0, ...tags.map((tag) => cleared[tag] ?? 0));
};

export default {
  async get(key, softTags) {
    const entry = await read(nameOf(key));
    if (!entry || (await clearedAt([...entry.tags, ...softTags])) > entry.timestamp) return undefined;
    return { ...entry, value: new Blob([Buffer.from(entry.value, "base64")]).stream() };
  },

  async set(key, pending) {
    const { value, ...entry } = await pending;
    const body = Buffer.from(await new Response(value).arrayBuffer());
    await write(nameOf(key), { ...entry, value: body.toString("base64") });
  },

  async refreshTags() {},

  getExpiration: clearedAt,

  async updateTags(tags) {
    const cleared = (await read("tags.json")) ?? {};
    for (const tag of tags) cleared[tag] = Date.now();
    await write("tags.json", cleared);
  },
};
