import { createHash } from "node:crypto";

const hash = (key: string) => createHash("sha256").update(key).digest("hex");

export const fetchPath = (key: string) => `fetches/${key}`;
export const pagePath = (key: string) => `pages/${hash(key)}`;
export const resultPath = (key: string) => `results/${hash(key)}`;

export function packEntry(entry: object): Buffer {
  const chunks: Uint8Array[] = [];
  let size = 0;
  const pack = (value: unknown): unknown => {
    if (value instanceof Uint8Array) {
      chunks.push(value);
      size += value.byteLength;
      return { $bytes: [size - value.byteLength, size] };
    }
    if (value instanceof Map) return { $map: [...value].map(([key, one]) => [key, pack(one)]) };
    return value;
  };
  const fields = Object.entries(entry).map(([name, value]) => [
    name,
    isPlainObject(value) ? Object.fromEntries(Object.entries(value).map(([key, one]) => [key, pack(one)])) : value,
  ]);
  const head = Buffer.from(JSON.stringify(Object.fromEntries(fields)));
  const length = Buffer.alloc(4);
  length.writeUInt32BE(head.byteLength);
  return Buffer.concat([length, head, ...chunks]);
}

export function unpackEntry<T>(packed: Buffer): T {
  const start = 4 + packed.readUInt32BE(0);
  const unpack = (value: unknown): unknown => {
    if (!isPlainObject(value)) return value;
    const { $bytes, $map } = value as Partial<{ $bytes: [number, number]; $map: [string, unknown][] }>;
    if ($bytes) return packed.subarray(start + $bytes[0], start + $bytes[1]);
    if ($map) return new Map($map.map(([key, one]) => [key, unpack(one)]));
    return value;
  };
  const entry = JSON.parse(packed.toString("utf8", 4, start));
  for (const [name, value] of Object.entries(entry)) {
    if (!isPlainObject(value)) continue;
    entry[name] = Object.fromEntries(Object.entries(value).map(([key, one]) => [key, unpack(one)]));
  }
  return entry;
}

const isPlainObject = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && Object.getPrototypeOf(value) === Object.prototype;
