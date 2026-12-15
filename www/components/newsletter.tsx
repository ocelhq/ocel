"use client";

import { type FormEvent, useState } from "react";

type State = { is: "ready" | "sending" | "done" } | { is: "failed"; because: string };

export function Newsletter() {
  const [state, setState] = useState<State>({ is: "ready" });

  async function join(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const body = JSON.stringify(Object.fromEntries(new FormData(event.currentTarget)));
    setState({ is: "sending" });
    const response = await fetch("/api/newsletter", { method: "POST", body }).catch(() => undefined);
    if (response?.ok) return setState({ is: "done" });
    const answer = (await response?.json().catch(() => undefined)) as { error?: string } | undefined;
    setState({ is: "failed", because: answer?.error ?? "Couldn't reach ocel.dev. Try again." });
  }

  if (state.is === "done") {
    return (
      <p role="status" className="text-fd-foreground">
        You're on the list.
      </p>
    );
  }
  return (
    <form onSubmit={join}>
      <div className="flex border border-fd-border">
        <input
          name="email"
          type="email"
          required
          autoComplete="email"
          aria-label="Email address"
          placeholder="you@example.com"
          className="min-w-0 flex-1 bg-fd-background px-4 py-3 font-mono text-[14px] text-fd-foreground placeholder:text-fd-muted-foreground"
        />
        <button
          type="submit"
          disabled={state.is === "sending"}
          className="shrink-0 cursor-pointer bg-fd-foreground px-5 text-[15px] font-semibold text-fd-background transition-opacity hover:opacity-85 disabled:opacity-60"
        >
          {state.is === "sending" ? "Sending…" : "Subscribe"}
        </button>
      </div>
      <input name="company" tabIndex={-1} autoComplete="off" aria-hidden="true" className="sr-only" />
      {state.is === "failed" && (
        <p role="alert" className="mt-2 text-[14px] text-red-600 dark:text-red-400">
          {state.because}
        </p>
      )}
    </form>
  );
}
