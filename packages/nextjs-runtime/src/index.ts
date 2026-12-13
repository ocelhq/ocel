import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { resolve } from "node:path";

import type { App } from "./app.ts";
import { filesIn } from "./files.ts";
import { createHandler } from "./server.ts";

const dir = import.meta.dirname;
const app: App = JSON.parse(readFileSync(resolve(dir, "app.json"), "utf8"));
app.root = resolve(dir, app.root);
const files = filesIn(process.env.OCEL_STATIC_DIR ?? resolve(app.root, "../../static"));

createServer(createHandler(app, files)).listen(Number(process.env.PORT ?? 3000));
