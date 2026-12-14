const cutRing = "M66.94 2.96 A50 50 0 1 0 98.62 38.33 L72.36 44.63 A23 23 0 1 1 57.79 28.36 Z";

export function Logo() {
  return (
    <span className="inline-flex items-center gap-[9px]">
      <svg viewBox="0 0 100 100" aria-hidden="true" className="size-5 flex-none">
        <path fill="var(--electric)" d={cutRing} />
      </svg>
      <span className="font-wordmark text-[1.475rem] leading-none font-extrabold tracking-[-0.04em] text-foreground">
        ocel
      </span>
      <span className="ml-1 border border-rule px-[5px] pt-1 pb-[3px] font-mono text-[11px] leading-none font-medium tracking-[0.14em] text-foreground uppercase">
        Alpha
      </span>
    </span>
  );
}
