import { RootProvider } from "fumadocs-ui/provider/next";
import type { Metadata } from "next";
import type { ReactNode } from "react";

import { fonts } from "./fonts";
import "./globals.css";

const description = "Run one command in a Next.js, Express or NestJS project, and it's live in your own AWS account.";

export const metadata: Metadata = {
  metadataBase: new URL("https://ocel.dev"),
  title: { default: "Ocel: deploy your app to your own AWS account", template: "%s - Ocel" },
  description,
  openGraph: { type: "website", siteName: "Ocel" },
  twitter: { card: "summary_large_image" },
};

export default function Layout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning className={fonts}>
      <body className="flex min-h-screen flex-col font-sans antialiased">
        <RootProvider search={{ enabled: false }}>{children}</RootProvider>
      </body>
    </html>
  );
}
