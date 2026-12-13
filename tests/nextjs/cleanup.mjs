#!/usr/bin/env node
import { rmSync } from "node:fs";

import { readState } from "./app.mjs";

const { pid, root } = readState();
try {
  process.kill(pid);
} catch {}
rmSync(root, { recursive: true, force: true });
