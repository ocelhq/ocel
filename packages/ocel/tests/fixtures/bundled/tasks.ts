import { task } from "../../../src/task/index.js";

export function evaluate(): void {
  task("bundled-task", { run: async () => {} });
}
