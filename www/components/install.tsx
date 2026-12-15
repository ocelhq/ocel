import { CodeBlockTab, CodeBlockTabs, CodeBlockTabsList, CodeBlockTabsTrigger } from "fumadocs-ui/components/codeblock";
import { ServerCodeBlock } from "fumadocs-ui/components/codeblock.rsc";

import { installMethods, skillCommand } from "@/lib/site";

const tabs = [...installMethods, ["Agent skill", skillCommand]];

export function Install() {
  return (
    <CodeBlockTabs defaultValue="npm" className="w-full">
      <CodeBlockTabsList>
        {tabs.map(([name]) => (
          <CodeBlockTabsTrigger key={name} value={name}>
            {name}
          </CodeBlockTabsTrigger>
        ))}
      </CodeBlockTabsList>
      {tabs.map(([name, command]) => (
        <CodeBlockTab key={name} value={name}>
          <ServerCodeBlock lang="bash" code={command} />
        </CodeBlockTab>
      ))}
    </CodeBlockTabs>
  );
}
