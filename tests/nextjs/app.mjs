import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

export const appDir = process.cwd();
export const buildLog = join(appDir, "ocel-build.log");
export const serverLog = join(appDir, "ocel-server.log");

const stateFile = join(appDir, "ocel-server.json");

export const readState = () => JSON.parse(readFileSync(stateFile, "utf8"));
export const writeState = (state) => writeFileSync(stateFile, JSON.stringify(state));
