import { Fragment, type ReactNode } from "react";

const green = "text-green-600 dark:text-green-500";
const red = "text-red-600 dark:text-red-500";
const yellow = "text-amber-600 dark:text-amber-400";
const bright = "text-fd-foreground";

function colored(line: string): ReactNode {
  let found = /^\$ (.*)$/.exec(line);
  if (found) {
    return (
      <>
        <span className="select-none">$ </span>
        <span className={bright}>{found[1]}</span>
      </>
    );
  }
  found = /^([✓✗!]) (.*?)( {2}\S.*)?$/.exec(line);
  if (found) {
    const mark = { "✓": green, "✗": red, "!": yellow }[found[1]];
    return (
      <>
        <span className={mark}>{found[1]}</span> <span className={bright}>{found[2]}</span>
        {found[3]}
      </>
    );
  }
  found = /^(\s+)([+-]) (.*)$/.exec(line);
  if (found) {
    return (
      <>
        {found[1]}
        <span className={found[2] === "+" ? green : red}>{found[2]}</span> {found[3]}
      </>
    );
  }
  found = /^(Error|Hint|Log):(.*)$/.exec(line);
  if (found) {
    return (
      <>
        <span className={found[1] === "Error" ? red : bright}>{found[1]}:</span>
        <span className={found[1] === "Log" ? undefined : bright}>{found[2]}</span>
      </>
    );
  }
  if (/^https?:\/\//.test(line)) {
    return <span className={bright}>{line}</span>;
  }
  return line;
}

export function TerminalOutput({ text, className = "" }: { text: string; className?: string }) {
  const body = text.replace(/^\n+|\n+$/g, "");
  const lines = body.split("\n");
  let offset = 0;
  return (
    <figure className={`m-0 min-w-0 border border-fd-border bg-fd-card ${className}`}>
      <pre className="m-0 overflow-x-auto p-5 font-mono text-[12.5px] leading-[1.85] text-fd-muted-foreground sm:text-[13px]">
        {lines.map((line) => {
          offset += line.length + 1;
          return (
            <Fragment key={offset}>
              {colored(line)}
              {offset <= body.length ? "\n" : null}
            </Fragment>
          );
        })}
      </pre>
    </figure>
  );
}

export function Terminal({ text }: { text: string }) {
  return <TerminalOutput text={text} className="not-prose my-4" />;
}
