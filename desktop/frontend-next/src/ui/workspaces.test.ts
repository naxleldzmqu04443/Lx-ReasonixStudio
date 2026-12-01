import { describe, expect, it } from "vitest";
import { draftRuntimesForWorkspace, nextSessionLimit, removeHint, sessionTime, sessionTipPosition, syncSearchTreeState } from "./Workspaces";

describe("removeHint", () => {
  it("says only what is true when nothing is open", () => {
    expect(removeHint(0, 0)).toBe("不会删除任何文件");
  });

  it("counts the panes the removal will close", () => {
    expect(removeHint(3, 0)).toBe("会先关掉 3 个面板；不会删除任何文件");
  });

  it("names the cost when closing would stop a turn", () => {
    expect(removeHint(3, 2)).toBe("会先关掉 3 个面板，其中 2 个还在跑；不会删除任何文件");
  });
});

describe("workspace session paging", () => {
  it("shows ten more once, all on the second click, then folds back", () => {
    expect(nextSessionLimit(5, 42)).toBe(15);
    expect(nextSessionLimit(15, 42)).toBe(42);
    expect(nextSessionLimit(42, 42)).toBe(5);
  });

  it("does not invent a timestamp for an old tree response", () => {
    expect(sessionTime()).toBe("时间未知");
  });
});

describe("draft workspace sessions", () => {
  const draft = { id: "draft", base: "/r/draft", root: "C:\\work", name: "work" };

  it("shows an unwritten runtime under its workspace", () => {
    expect(draftRuntimesForWorkspace("C:\\work", [draft], [])).toEqual([draft]);
  });

  it("does not duplicate persisted, foreign, or already-bound runtimes", () => {
    const persisted = { ...draft, id: "saved", sessionPath: "C:\\work\\sessions\\one.jsonl" };
    const foreign = { ...draft, id: "foreign", root: "C:\\other" };
    const sessions = [{ path: "one.jsonl", name: "one", runtimeId: "draft" }];
    expect(draftRuntimesForWorkspace("C:\\work", [draft, persisted, foreign], sessions)).toEqual([]);
  });
});

describe("search result session state", () => {
  it("updates a clicked result from the live tree without adding unrelated sessions", () => {
    const results = [{
      root: "C:\\work",
      name: "work",
      sessions: [{ path: "one.jsonl", name: "one" }],
    }];
    const current = [{
      root: "C:\\work",
      name: "work",
      open: true,
      sessions: [
        { path: "one.jsonl", name: "one", runtimeId: "runtime-1" },
        { path: "unrelated.jsonl", name: "unrelated" },
      ],
    }];

    expect(syncSearchTreeState(results, current)).toEqual([{
      ...results[0],
      open: true,
      sessions: [{ path: "one.jsonl", name: "one", runtimeId: "runtime-1", copies: undefined }],
    }]);
  });
});

describe("session tooltip", () => {
  it("converts screen coordinates back through interface zoom", () => {
    const position = sessionTipPosition({ left: 22, right: 338, top: 69 }, { width: 1300, height: 900 }, 1.15);
    expect(position.left).toBeCloseTo(338 / 1.15 + 8);
    expect(position.top).toBeCloseTo(60);
  });
});
