"use client";

import { useTheme } from "next-themes";

export function ThemeButton({ className }: { className: string }) {
  const { resolvedTheme, setTheme } = useTheme();
  return (
    <button
      type="button"
      aria-label="Switch between light and dark"
      className={className}
      onClick={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")}
    >
      <svg viewBox="0 0 24 24" aria-hidden="true" className="size-4">
        <circle cx="12" cy="12" r="10" fill="none" stroke="currentColor" strokeWidth="2" />
        <path fill="currentColor" d="M12 2a10 10 0 0 1 0 20Z" />
      </svg>
    </button>
  );
}
