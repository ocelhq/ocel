type Node = { type: string; lang?: string | null; value?: string; children?: Node[] };

const terminal = (text = ""): Node & Record<string, unknown> => ({
  type: "mdxJsxFlowElement",
  name: "Terminal",
  attributes: [{ type: "mdxJsxAttribute", name: "text", value: text }],
  children: [],
});

export function remarkTerminal() {
  const walk = (node: Node) => {
    node.children?.forEach((child, at, siblings) => {
      if (child.type === "code" && child.lang === "terminal") {
        siblings[at] = terminal(child.value);
      } else {
        walk(child);
      }
    });
  };
  return walk;
}
