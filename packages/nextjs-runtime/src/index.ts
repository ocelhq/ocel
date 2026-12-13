import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { resolve } from "node:path";

import type { App } from "./app.ts";
import { createHandler } from "./server.ts";
import { folderStore, type Storage } from "./storage.ts";

const dir = import.meta.dirname;
const app: App = JSON.parse(readFileSync(resolve(dir, "app.json"), "utf8"));
app.root = resolve(dir, app.root);
const given = (globalThis as Record<symbol, unknown>)[Symbol.for("ocel.storage")] as Storage | undefined;
const local = process.env.OCEL_STORAGE_DIR ?? resolve(app.root, "../../storage");
const storage = given ?? { release: folderStore(resolve(local, "release")), app: folderStore(resolve(local, "app")) };

createServer(createHandler(app, storage)).listen(Number(process.env.PORT ?? 3000));
