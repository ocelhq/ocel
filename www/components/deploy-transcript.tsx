const created = [
  ["aws:cloudfront:Function", "ocel-shop-production-shop-us-east-1"],
  ["aws:cloudfront:Distribution", "E2QWRUHAPOMQZL"],
  ["aws:iam:Role", "ocel-shop-production-shop-us-east-1"],
  ["aws:logs:LogGroup", "/aws/lambda/web/ocel-shop-production-shop"],
  ["aws:logs:LogGroup", "/aws/lambda/web/ocel-shop-production-shop.local"],
  ["aws:lambda:WebFunction", "ocel-shop-production-shop"],
] as const;

const typeWidth = Math.max(...created.map(([type]) => type.length)) + 2;

function Step({ name, took }: { name: string; took: string }) {
  return (
    <>
      <span className="text-[#3ecf7a]">✓</span> <span className="text-terminal-ink">{name}</span>
      {`  ${took}\n`}
    </>
  );
}

export function DeployTranscript() {
  return (
    <figure className="m-0 min-w-0 border-[1.5px] border-rule bg-terminal shadow-[6px_6px_0_0_var(--hard-shadow)]">
      <pre className="m-0 overflow-x-auto p-5 font-mono text-[12.5px] leading-[1.85] text-terminal-foreground sm:text-[13px]">
        <span className="select-none">$ </span>
        <span className="text-terminal-ink">ocel deploy -p aws</span>
        {'\nproject "shop" → aws 1234…9012, us-east-1\n\n'}
        <Step name={'Building app "shop"'} took="4.1s" />
        <Step name={'Releasing app "shop"'} took="30.5s" />
        {created.map(([type, id]) => (
          <span key={type + id}>
            {"  "}
            <span className="text-[#3ecf7a]">+</span>
            {` ${type.padEnd(typeWidth)}${id}\n`}
          </span>
        ))}
        <Step name={'Promoting app "shop"'} took="2m59s" />
        {"\n"}
        <span className="text-terminal-ink">https://d1v7k2m9xq4c8a.cloudfront.net</span>
      </pre>
    </figure>
  );
}
