import Link from "next/link";

import { Logo } from "@/components/logo";
import { ThemeButton } from "@/components/theme-button";

export const github = "https://github.com/ocelhq/ocel";
export const container = "mx-auto w-full max-w-[1180px] px-5 md:px-10";

export function Kenya() {
  return (
    <span role="img" aria-label="Kenya">
      🇰🇪
    </span>
  );
}

export function SiteHeader() {
  return (
    <header className="sticky top-0 z-10 border-b border-fd-border bg-fd-background/85 backdrop-blur-md">
      <nav
        aria-label="Main"
        className={`${container} flex h-14 items-center gap-6 text-[15px] text-fd-muted-foreground`}
      >
        <Link href="/" aria-label="Ocel, home" className="mr-auto">
          <Logo />
        </Link>
        <Link href="/docs" className="hover:text-fd-foreground">
          Docs
        </Link>
        <Link href="/about" className="hover:text-fd-foreground">
          About
        </Link>
        <a href={github} className="hover:text-fd-foreground">
          GitHub
        </a>
        <ThemeButton className="-mx-2 grid size-8 cursor-pointer place-items-center hover:text-fd-foreground" />
      </nav>
    </header>
  );
}

export function SiteFooter() {
  return (
    <footer className="mt-auto border-t border-fd-border">
      <div className={`${container} flex flex-wrap gap-x-6 gap-y-3 py-8 text-[14px] text-fd-muted-foreground`}>
        <Link href="/docs" className="hover:text-fd-foreground">
          Docs
        </Link>
        <Link href="/about" className="hover:text-fd-foreground">
          About
        </Link>
        <a href={github} className="hover:text-fd-foreground">
          GitHub
        </a>
        <Link href="/telemetry" className="hover:text-fd-foreground">
          Telemetry
        </Link>
      </div>
    </footer>
  );
}
