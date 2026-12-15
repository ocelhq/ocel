"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { type Column, type Status, statuses } from "@/lib/roadmap";

const done = "text-emerald-600 dark:text-emerald-500";

function StatusIcon({ status }: { status: Status }) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 16 16"
      className={`size-4 shrink-0 fill-none stroke-current ${status === "Completed" ? done : ""}`}
    >
      <circle cx="8" cy="8" r="7.25" strokeWidth="1.5" className={status === "Completed" ? "fill-current" : ""} />
      {status === "Completed" && <path d="m5 8.25 2 2 4-4.25" strokeWidth="1.5" className="stroke-fd-background" />}
      {status === "In progress" && <path d="M8 4a4 4 0 0 1 0 8z" className="fill-current stroke-none" />}
    </svg>
  );
}

const tone = (status: Status) => (status === "Not started" ? "text-fd-muted-foreground" : "text-fd-foreground");

function Legend() {
  return (
    <ul className="flex flex-wrap gap-x-6 gap-y-2 text-[14px]">
      {statuses.map((status) => (
        <li key={status} className={`flex items-center gap-2 ${tone(status)}`}>
          <StatusIcon status={status} />
          {status}
        </li>
      ))}
    </ul>
  );
}

function Arrow({
  label,
  flip,
  disabled,
  onClick,
}: {
  label: string;
  flip?: boolean;
  disabled: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
      className="grid size-9 place-items-center border border-fd-border text-fd-foreground transition-colors hover:bg-fd-accent disabled:pointer-events-none disabled:opacity-35"
    >
      <svg
        aria-hidden="true"
        viewBox="0 0 16 16"
        className={`size-4 fill-none stroke-current ${flip ? "rotate-180" : ""}`}
      >
        <path d="m10 3.5-4.5 4.5 4.5 4.5" strokeWidth="1.5" />
      </svg>
    </button>
  );
}

const fadeWidth = "5rem";

function fade({ start, end }: { start: boolean; end: boolean }) {
  const left = start ? "0px" : fadeWidth;
  const right = end ? "0px" : fadeWidth;
  return `linear-gradient(to right, transparent, black ${left}, black calc(100% - ${right}), transparent)`;
}

export function Roadmap({ columns }: { columns: Column[] }) {
  const board = useRef<HTMLElement>(null);
  const [edges, setEdges] = useState({ start: true, end: false });

  const measure = useCallback(() => {
    const el = board.current;
    if (el) setEdges({ start: el.scrollLeft <= 1, end: el.scrollLeft + el.clientWidth >= el.scrollWidth - 1 });
  }, []);

  useEffect(() => {
    measure();
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, [measure]);

  const move = (direction: number) => {
    const el = board.current;
    const column = el?.firstElementChild;
    if (!el || !(column instanceof HTMLElement)) return;
    const gap = Number.parseFloat(getComputedStyle(el).columnGap) || 0;
    const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    el.scrollBy({ left: direction * (column.offsetWidth + gap), behavior: still ? "auto" : "smooth" });
  };

  return (
    <div>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <Legend />
        <div className={`flex gap-2 ${edges.start && edges.end ? "invisible" : ""}`}>
          <Arrow label="Earlier columns" disabled={edges.start} onClick={() => move(-1)} />
          <Arrow label="Later columns" flip disabled={edges.end} onClick={() => move(1)} />
        </div>
      </div>
      <section
        ref={board}
        onScroll={measure}
        aria-label="Roadmap"
        // biome-ignore lint/a11y/noNoninteractiveTabindex: a region that scrolls needs the keyboard
        tabIndex={0}
        style={{ maskImage: fade(edges) }}
        className="relative mt-8 grid snap-x snap-mandatory auto-cols-[82%] grid-flow-col gap-5 overflow-x-auto [scrollbar-width:none] sm:auto-cols-[calc((100%-2.5rem)/2.3)] lg:auto-cols-[calc((100%-3.75rem)/3.3)] [&::-webkit-scrollbar]:hidden"
      >
        {columns.map(({ area, items }) => {
          const finished = items.filter(({ status }) => status === "Completed").length;
          return (
            <div key={area} className="snap-start">
              <div className="flex items-baseline justify-between">
                <h3 className="font-heading text-[17px] font-semibold tracking-[-0.01em] text-fd-foreground">{area}</h3>
                <span className="font-mono text-[12px] text-fd-muted-foreground">
                  {finished}/{items.length}
                </span>
              </div>
              <div aria-hidden className="mt-3 mb-4 h-1 bg-fd-border">
                <div
                  className="h-full bg-emerald-600 dark:bg-emerald-500"
                  style={{ width: `${(finished / items.length) * 100}%` }}
                />
              </div>
              <ul className="grid gap-px border border-fd-border bg-fd-border">
                {items.map(({ name, status }) => (
                  <li
                    key={name}
                    className={`flex items-start gap-3 bg-fd-background px-4 py-3.5 text-[15px] leading-[1.4] ${tone(status)}`}
                  >
                    <span className="mt-[3px]">
                      <StatusIcon status={status} />
                      <span className="sr-only">{status}: </span>
                    </span>
                    <span className={status === "Completed" ? "text-fd-muted-foreground line-through" : ""}>
                      {name}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          );
        })}
      </section>
    </div>
  );
}
