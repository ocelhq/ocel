import type { NextAdapter } from "next";

type Config = Parameters<NonNullable<NextAdapter["modifyConfig"]>>[0];
type Outputs = Parameters<NonNullable<NextAdapter["onBuildComplete"]>>[0]["outputs"];

export type Refusal = { message: string; hint: string };

export function refuseConfig(config: Config): Refusal | undefined {
  if (config.output === "export") {
    return {
      message: 'this app sets output: "export", and static exports aren\'t supported yet',
      hint: 'remove output: "export" from the Next.js config',
    };
  }
  const replaced = (["cacheHandler", "cacheHandlers"] as const).find((name) => hasValue(config[name]));
  if (replaced) {
    return {
      message: `this app sets ${replaced}, and ocel brings its own cache`,
      hint: `remove ${replaced} from the Next.js config`,
    };
  }
  return undefined;
}

export function refuseOutputs(outputs: Outputs): Refusal | undefined {
  const written = [...outputs.pagesApi, ...outputs.appRoutes, outputs.middleware].find(
    (output) => (output?.runtime as string | undefined) === "go",
  );
  if (!written) return undefined;
  return {
    message: `${written.sourcePage} is written in Go, which Next.js still calls experimental`,
    hint: "write it in TypeScript or JavaScript",
  };
}

const hasValue = (setting: unknown) =>
  typeof setting === "object" && setting !== null
    ? Object.values(setting).some((value) => value !== undefined)
    : Boolean(setting);
