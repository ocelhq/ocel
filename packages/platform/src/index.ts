export type Stored = { body: Buffer; version: string };

export type Store = {
  read(path: string, unless?: { version: string }): Promise<Stored | "unchanged" | undefined>;
  write(path: string, body: Buffer, replacing?: { version: string | undefined }): Promise<boolean>;
};

export type Cdn = { clear(tags: string[]): Promise<void> };

export type Platform = {
  release: Store;
  app: Store;
  cdn?: Cdn;
  waitUntil(work: Promise<unknown>): void;
};

const platform = Symbol.for("ocel.platform");
const shared = globalThis as { [platform]?: Platform };

export const givenPlatform = (): Platform | undefined => shared[platform];

export function givePlatform(given: Platform): void {
  shared[platform] = given;
}
