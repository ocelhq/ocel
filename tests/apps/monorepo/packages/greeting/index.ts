import ms from "ms";

import { message } from "./message";

export const greet = (): string => (ms("1s") === 1000 ? message : "ms is broken");
