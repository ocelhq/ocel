import type { NextAdapter } from "next";

export type Complete = Parameters<NonNullable<NextAdapter["onBuildComplete"]>>[0];
export type Outputs = Complete["outputs"];
