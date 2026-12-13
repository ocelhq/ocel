import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { resolve } from "node:path";

import { givenPlatform } from "@ocel-internal/platform";

import type { App } from "./app.ts";
import { createHandler } from "./server.ts";
import { folderPlatform } from "./storage.ts";

const dir = import.meta.dirname;
const app: App = JSON.parse(readFileSync(resolve(dir, "app.json"), "utf8"));
app.root = resolve(dir, app.root);
const platform = givenPlatform() ?? folderPlatform(process.env.OCEL_STORAGE_DIR ?? resolve(app.root, "../../storage"));

createServer(createHandler(app, platform)).listen(Number(process.env.PORT ?? 3000));
