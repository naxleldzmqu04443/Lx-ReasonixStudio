import type { Item } from "./session_types";
// 与工具卡渲染同源的文本工具（参数摘录 = 卡上真正显示的那 96 字）。
import { goalUpdate, shortArgs } from "../ui/args";
import { t } from "../i18n";

/** Searching the conversation reads the rows, never the document: the transcript
 *  mounts a few dozen cards out of however many the session holds, so anything
 *  reading the DOM can only see the part that happens to be on screen. */
export interface Hit {
  id: string;
  row: number;
  at: number;
}

/** Everything a row says, in reading order. Exhaustive over Item on purpose: a
 *  new kind of card has to answer what text it carries. */
export function saidBy(it: Item): string[] {
  switch (it.t) {
    case "user":
      // 附件协议标记不显示在消息正文中，也不能占用卡内命中序号。
      return [it.text.replace(/\s*\[(?:user_image|referenced_image)\b[^\]]*\]/g, "").trim()];
    case "say":
      // 思考折叠时整块不在界面上，命中也无处显示 —— 搜索只认看得见的内容
      // （与跨会话 history-search 的索引口径一致，那边本就不索引 reasoning）。
      return [it.text];
    case "tool": {
      // 与卡上渲染同源（ToolCard 的取舍决定了这里能有什么）：
      // - 参数栏显示的是 shortArgs 的 96 字摘录 —— JSON 全文在数据层就被
      //   截掉，DOM 从未见过尾部，搜了也跳不到；
      // - todo_write 的参数栏是计划清单（Steps），原始 JSON 不渲染；
      // - update_goal 只显示状态与 reason —— reason 补进来，其余 JSON 不索引。
      const shown = it.tool.resolvedName || it.tool.name;
      const goal = shown === "update_goal" ? goalUpdate(it.tool.args) : null;
      const echoed = !!it.tool.err && it.tool.err.trim() === (it.tool.output ?? "").trim();
      const viewImage = shown === "view_image";
      const image = viewImage || shown === "show_image";
      // 顺序严格镜像 ToolCard 的 data-search-body：
      // 参数 → diff/goal/普通输出 → error → 各子调用参数/输出/error → 委派回传。
      // 工具标题、状态、按钮是 UI 文案，不进正文索引；否则本地化后无法与
      // 数据层一一对应，并会把后续每个 k 都推偏。
      const parts = [
        ...(shown === "todo_write" ? [] : [it.tool.args ? shortArgs(it.tool.args) : ""]),
        viewImage ? t("查看图片") : "",
        it.tool.diff ?? "",
        goal?.reason ?? "",
        ...(!image && !it.tool.diff && !goal && shown !== "todo_write" && !echoed && it.children.length === 0
          ? [it.tool.output ?? ""]
          : []),
        it.tool.err ?? "",
        ...it.children.flatMap((c) => {
          const childName = c.resolvedName || c.name;
          const childViewImage = childName === "view_image";
          const childImage = childViewImage || childName === "show_image";
          return [
            c.args ? shortArgs(c.args) : "",
            childViewImage ? t("查看图片") : "",
            childImage ? "" : c.output ?? "",
            c.err ?? "",
          ];
        }),
        ...(it.children.length > 0 ? [it.tool.output ?? ""] : []),
      ];
      return parts;
    }
    case "reads":
      return it.tools.flatMap((c) => [c.name, c.args ?? "", c.output ?? "", c.err ?? ""]);
    case "guardian":
      return [it.g.tool, it.g.subject, it.g.rationale ?? ""];
    case "approval":
      return [it.a.tool, it.a.subject, it.a.reason ?? ""];
    case "ask":
      return it.ask.questions.flatMap((q) => [q.header ?? "", q.prompt, ...q.options.map((o) => o.label)]);
    case "compaction":
      return [it.c.summary ?? ""];
    case "remember":
      return [it.m.title, it.m.description, it.m.body];
    case "receipt":
      return [
        ...(it.r.changes ?? []).map((c) => c.path),
        ...(it.r.verifications ?? []).map((v) => v.command),
        ...(it.r.gaps ?? []).map((g) => `${g.kind} ${g.detail ?? ""}`),
        ...(it.r.risks ?? []),
        ...(it.r.unverified ?? []),
      ];
    case "extension":
      return [it.ext.pluginId, it.ext.card?.title ?? "", it.ext.card?.text ?? "", it.ext.card?.markdown ?? "",
        it.ext.notification?.title ?? "", it.ext.notification?.body ?? "", it.ext.status?.label ?? ""];
    case "notice":
      return [it.text, it.detail ?? ""];
  }
}

// A row's text cannot change without the row being replaced, so the fold is
// cached against the object and a growing session pays only for what it grew.
const folded = new WeakMap<Item, string>();

function haystack(it: Item): string {
  const held = folded.get(it);
  if (held !== undefined) return held;
  const made = saidBy(it).filter(Boolean).join("\n").toLocaleLowerCase();
  folded.set(it, made);
  return made;
}

export function search(items: Item[], query: string): Hit[] {
  const needle = query.trim().toLocaleLowerCase();
  if (!needle) return [];
  const out: Hit[] = [];
  for (let row = 0; row < items.length; row++) {
    const hay = haystack(items[row]);
    for (let at = hay.indexOf(needle); at >= 0; at = hay.indexOf(needle, at + needle.length)) {
      out.push({ id: items[row].id, row, at });
      if (out.length >= MAX) return out;
    }
  }
  return out;
}

/** Past this the count stops being a number anyone acts on. Reported as "{n}+"
 *  rather than silently cut. */
export const MAX = 2000;

/** Wraps in both directions: stopping at the last hit makes the reader find the
 *  first one by hand. */
export const stepped = (index: number, total: number, by: 1 | -1) =>
  total === 0 ? 0 : (index + by + total) % total;
