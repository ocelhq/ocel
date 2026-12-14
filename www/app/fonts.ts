import localFont from "next/font/local";

const grotesk = localFont({
  src: "../node_modules/@ocelhq/theme/fonts/space-grotesk/space-grotesk-latin-300-700.woff2",
  weight: "300 700",
  variable: "--font-grotesk",
});
const plexSans = localFont({
  src: "../node_modules/@ocelhq/theme/fonts/ibm-plex-sans/ibm-plex-sans-latin-100-700.woff2",
  weight: "100 700",
  variable: "--font-plex-sans",
});
const plexMono = localFont({
  src: [
    { path: "../node_modules/@ocelhq/theme/fonts/ibm-plex-mono/ibm-plex-mono-latin-400.woff2", weight: "400" },
    { path: "../node_modules/@ocelhq/theme/fonts/ibm-plex-mono/ibm-plex-mono-latin-500.woff2", weight: "500" },
  ],
  variable: "--font-plex-mono",
});
const archivo = localFont({
  src: "../node_modules/@ocelhq/theme/fonts/archivo/archivo-latin-800.woff2",
  weight: "800",
  variable: "--font-archivo",
});

export const fonts = [grotesk, plexSans, plexMono, archivo].map(({ variable }) => variable).join(" ");
