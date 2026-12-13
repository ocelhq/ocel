#!/usr/bin/env node
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { appDir, buildLog, readState, serverLog } from "./app.mjs";

console.log(`BUILD_ID: ${readFileSync(join(appDir, ".next", "BUILD_ID"), "utf8").trim()}`);
console.log(`DEPLOYMENT_ID: ${readState().deploymentId}`);
console.log("IMMUTABLE_ASSET_TOKEN: undefined");
for (const log of [buildLog, serverLog]) if (existsSync(log)) console.log(readFileSync(log, "utf8"));
