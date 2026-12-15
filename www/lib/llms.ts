import { llms } from "fumadocs-core/source";

import { installMethods, siteUrl, skillCommand } from "@/lib/site";
import { source } from "@/lib/source";

const install = [
  "```bash",
  ...installMethods.map(([name, command]) => `# ${name}\n${command}`),
  "```",
  "",
  "Give a coding agent the Ocel skill with:",
  "",
  "```bash",
  skillCommand,
  "```",
].join("\n");

export const markdownUrl = (url: string) => `${url}.md`;

const about =
  "> Ocel is a command-line tool that deploys Node.js apps, Next.js included, to the user's own AWS account with `ocel deploy`.";

export function agentIndex() {
  return docsForAgents.index().replace(/^# Docs\n/, `# Ocel docs\n\n${about}\n`);
}

export const docsForAgents = llms(source, {
  renderUrl: (item) => siteUrl + markdownUrl(item.url),
  renderPage: async (page) => {
    const body = (await page.data.getText("processed")).replace(/<Install\s*\/>/g, install);
    return `# ${page.data.title}\n\n${page.data.description ?? ""}\n\n${body}`;
  },
});
