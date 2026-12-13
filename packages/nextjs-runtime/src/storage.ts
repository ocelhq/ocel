import { createHash, randomUUID } from "node:crypto";
import { mkdir, readFile, rename, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";

export type Stored = { body: Buffer; version: string };

export type Store = {
  read(path: string, unless?: { version: string }): Promise<Stored | "unchanged" | undefined>;
  write(path: string, body: Buffer, replacing?: { version: string | undefined }): Promise<boolean>;
};

export type Storage = { release: Store; app: Store };

export function folderStore(dir: string): Store {
  let writing: Promise<unknown> = Promise.resolve();
  const read = async (path: string) => {
    const body = await readFile(join(dir, path)).catch((error: NodeJS.ErrnoException) => {
      if (error.code === "ENOENT" || error.code === "EISDIR") return undefined;
      throw error;
    });
    return body && { body, version: createHash("sha256").update(body).digest("hex").slice(0, 16) };
  };
  const write = async (path: string, body: Buffer) => {
    const file = join(dir, path);
    await mkdir(dirname(file), { recursive: true });
    const written = `${file}.${randomUUID()}`;
    await writeFile(written, body);
    await rename(written, file);
  };
  return {
    async read(path, unless) {
      const stored = await read(path);
      return stored && stored.version === unless?.version ? "unchanged" : stored;
    },
    write(path, body, replacing) {
      const written = writing.then(async () => {
        if (replacing && (await read(path))?.version !== replacing.version) return false;
        await write(path, body);
        return true;
      });
      writing = written.catch(() => {});
      return written;
    },
  };
}

export const inFolder = (store: Store, folder: string): Store => ({
  read: (path, unless) => store.read(`${folder}/${path}`, unless),
  write: (path, body, replacing) => store.write(`${folder}/${path}`, body, replacing),
});
