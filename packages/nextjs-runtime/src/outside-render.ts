import { AsyncLocalStorage } from "node:async_hooks";

import type { Store } from "@ocel-internal/platform";

export const outsideRender = AsyncLocalStorage.snapshot();

export const now = (): number => outsideRender(Date.now);

export const storeOutsideRender = (store: Store): Store => ({
  read: (path, unless) => outsideRender(() => store.read(path, unless)),
  write: (path, body, replacing) => outsideRender(() => store.write(path, body, replacing)),
});
