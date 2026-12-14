"use client";

import { useState } from "react";

const shownFor = 1600;

export function CopyCommand({ command }: { command: string }) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    await navigator.clipboard.writeText(command);
    setCopied(true);
    setTimeout(() => setCopied(false), shownFor);
  }

  return (
    <button
      type="button"
      onClick={copy}
      className="flex cursor-pointer items-center justify-between gap-6 border-[1.5px] border-rule bg-background px-4 py-3 text-left font-mono text-[14px] text-foreground transition-colors hover:bg-muted"
    >
      <span>
        <span className="text-muted-foreground select-none">$ </span>
        {command}
      </span>
      <span aria-live="polite" className={copied ? "text-go" : "text-muted-foreground"}>
        {copied ? "Copied" : "Copy"}
      </span>
    </button>
  );
}
