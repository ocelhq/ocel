import { TerminalOutput } from "@/components/terminal-output";

const created = [
  ["aws:cloudfront:Function", "ocel-shop-production-shop-us-east-1"],
  ["aws:cloudfront:Distribution", "E2QWRUHAPOMQZL"],
  ["aws:iam:Role", "ocel-shop-production-shop-us-east-1"],
  ["aws:logs:LogGroup", "/aws/lambda/web/ocel-shop-production-shop"],
  ["aws:logs:LogGroup", "/aws/lambda/web/ocel-shop-production-shop.local"],
  ["aws:lambda:WebFunction", "ocel-shop-production-shop"],
] as const;

const typeWidth = Math.max(...created.map(([type]) => type.length)) + 2;

const transcript = [
  "$ ocel deploy -p aws",
  'project "shop" → aws 1234…9012, us-east-1',
  "",
  '✓ Building app "shop"  4.1s',
  '✓ Releasing app "shop"  30.5s',
  ...created.map(([type, id]) => `  + ${type.padEnd(typeWidth)}${id}`),
  '✓ Promoting app "shop"  2m59s',
  "",
  "https://d1v7k2m9xq4c8a.cloudfront.net",
].join("\n");

export function DeployTranscript() {
  return <TerminalOutput text={transcript} />;
}
