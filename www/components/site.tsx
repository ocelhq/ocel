import Link from "next/link";

import { Logo } from "@/components/logo";

const github = "https://github.com/ocelhq/ocel";
export const container = "mx-auto w-full max-w-[1180px] px-5 md:px-10";

export function SiteHeader() {
  return (
    <header className="sticky top-0 z-10 border-b-[1.5px] border-rule bg-background/85 backdrop-blur-md">
      <nav aria-label="Main" className={`${container} flex h-14 items-center gap-6 text-[15px] text-muted-foreground`}>
        <Link href="/" aria-label="Ocel, home" className="mr-auto">
          <Logo />
        </Link>
        <Link href="/docs" className="hover:text-foreground">
          Docs
        </Link>
        <a href={github} className="hover:text-foreground">
          GitHub
        </a>
      </nav>
    </header>
  );
}

export function SiteFooter() {
  return (
    <footer className="mt-auto border-t-[1.5px] border-rule">
      <div className={`${container} flex gap-6 py-8 text-[14px] text-muted-foreground`}>
        <Link href="/docs" className="hover:text-foreground">
          Docs
        </Link>
        <a href={github} className="hover:text-foreground">
          GitHub
        </a>
        <Link href="/telemetry" className="hover:text-foreground">
          Telemetry
        </Link>
      </div>
    </footer>
  );
}
