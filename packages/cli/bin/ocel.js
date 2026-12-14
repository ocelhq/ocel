#!/usr/bin/env node
import { spawn } from "node:child_process";
import { createRequire } from "node:module";
import { constants } from "node:os";

const target = `${process.platform}-${process.arch}`;
const supported = ["darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64"];

const fail = (message) => {
  console.error(message);
  process.exit(1);
};

const findBinary = () => {
  if (!supported.includes(target)) {
    fail(`ocel runs on macOS and Linux, not ${target}. On Windows, use WSL.`);
  }
  try {
    return createRequire(import.meta.url).resolve(`@ocel/cli-${target}/bin/ocel`);
  } catch {
    fail(`@ocel/cli-${target} is missing. Install @ocel/cli again, without leaving out optional dependencies.`);
  }
};

const ocel = spawn(findBinary(), process.argv.slice(2), { stdio: "inherit" });
process.on("SIGINT", () => {});
process.on("SIGTERM", () => ocel.kill("SIGTERM"));
ocel.on("error", (error) => fail(`can't run ocel: ${error.message}`));
ocel.on("exit", (code, signal) => process.exit(code ?? 128 + constants.signals[signal]));
