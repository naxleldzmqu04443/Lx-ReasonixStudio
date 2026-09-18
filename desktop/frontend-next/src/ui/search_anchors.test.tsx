import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import { SayCard } from "./cards/SayCard";
import { ToolCard } from "./cards/ToolCard";
import { UserCard } from "./cards/UserCard";
vi.mock("./Markdown", () => ({ Markdown: ({ text }: { text: string }) => <div>{text}</div> }));
it("anchors user, AI and tool text with the transcript item ID", () => {
  const user = renderToStaticMarkup(<UserCard item={{t: "user", id: "user-search", text: "needle"} as Parameters<typeof UserCard>[0]["item"]} />);
  const say = renderToStaticMarkup(<SayCard item={{t: "say", id: "say-search", text: "needle", done: true} as Parameters<typeof SayCard>[0]["item"]} />);
  const tool = renderToStaticMarkup(<ToolCard itemId="tool-search" tool={{id: "different-tool-id", name: "bash", readOnly: true, output: "needle"}} running={false} searchHit />);
  for (const [html, id] of [[user, "user-search"], [say, "say-search"], [tool, "tool-search"]]) {
    expect(html).toContain(`data-item="${id}"`);
    expect(html).toContain("needle");
  }
});
