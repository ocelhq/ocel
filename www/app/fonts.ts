import { Geist, Geist_Mono, Space_Grotesk } from "next/font/google";

const sans = Geist({ subsets: ["latin"], variable: "--font-geist-sans" });
const mono = Geist_Mono({ subsets: ["latin"], variable: "--font-geist-mono" });
const heading = Space_Grotesk({ subsets: ["latin"], variable: "--font-grotesk" });

export const fonts = `${sans.variable} ${mono.variable} ${heading.variable}`;
