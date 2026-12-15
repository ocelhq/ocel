export const siteUrl = "https://ocel.dev";

export const installMethods = [
  ["npm", "npm install -g @ocel/cli"],
  ["curl", "curl -fsSL https://ocel.dev/install.sh | sh"],
  ["Homebrew", "brew install --cask ocelhq/tap/ocel"],
] as const;

export const skillCommand = "npx skills add ocelhq/ocel";
