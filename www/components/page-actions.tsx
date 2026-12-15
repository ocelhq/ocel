"use client";

import { Popover, PopoverContent, PopoverTrigger } from "fumadocs-ui/components/ui/popover";
import { useState } from "react";

const button =
  "inline-flex h-7 items-center gap-1.5 border border-transparent px-2 font-mono text-[11px] tracking-[0.06em] text-fd-muted-foreground uppercase transition-colors hover:border-fd-border hover:text-fd-foreground data-[state=open]:border-fd-border data-[state=open]:text-fd-foreground";

function ask(markdown: string) {
  return `Read ${markdown}, I want to ask questions about it.`;
}

export function PageActions({ markdown }: { markdown: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    const text = await fetch(markdown).then((response) => response.text());
    await navigator.clipboard.writeText(text);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };
  const absolute = new URL(markdown, "https://ocel.dev").href;
  const places = [
    ["View as Markdown", markdown],
    ["Open in ChatGPT", `https://chatgpt.com/?hints=search&q=${encodeURIComponent(ask(absolute))}`],
    ["Open in Claude", `https://claude.ai/new?q=${encodeURIComponent(ask(absolute))}`],
  ];
  return (
    <div className="-mr-2 flex shrink-0 gap-1">
      <button type="button" className={button} onClick={copy}>
        {copied ? "Copied" : "Copy MD"}
      </button>
      <Popover>
        <PopoverTrigger className={button}>
          Open in
          <svg aria-hidden="true" viewBox="0 0 16 16" className="size-3.5 fill-none stroke-current">
            <path d="m4 6 4 4 4-4" strokeWidth="1.5" />
          </svg>
        </PopoverTrigger>
        <PopoverContent align="end" className="flex w-52 flex-col p-1">
          {places.map(([name, href]) => (
            <a
              key={name}
              href={href}
              target="_blank"
              rel="noreferrer"
              className="px-2.5 py-2 text-[13px] text-fd-muted-foreground hover:bg-fd-accent hover:text-fd-foreground"
            >
              {name}
            </a>
          ))}
        </PopoverContent>
      </Popover>
    </div>
  );
}
