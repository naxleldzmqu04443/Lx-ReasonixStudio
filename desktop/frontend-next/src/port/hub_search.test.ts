import { afterEach, describe, expect, it, vi } from "vitest";
import { SseHub, type SessionSearchProgress } from "./hub";

afterEach(() => vi.unstubAllGlobals());

describe("session search stream", () => {
  it("reports incremental progress and returns the final grouped results", async () => {
    const encoder = new TextEncoder();
    const chunks = [
      '{"phase":"indexing","scanned":0,"total":0,"matches":0}\n{"phase":"searching",',
      '"scanned":1,"total":2,"matches":1}\n',
      '{"phase":"done","scanned":2,"total":2,"matches":1,"results":[{"root":"/work","name":"work","sessions":[{"path":"/one.jsonl","name":"one"}]}]}\n',
    ];
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        for (const chunk of chunks) controller.enqueue(encoder.encode(chunk));
        controller.close();
      },
    });
    const fetchMock = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response(body, { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const progress: SessionSearchProgress[] = [];

    const results = await new SseHub().searchSessions(
      { query: "power*xml", caseSensitive: false, content: true },
      (update) => progress.push(update),
    );

    expect(progress.map((update) => update.phase)).toEqual(["indexing", "searching", "done"]);
    expect(progress.at(-1)).toMatchObject({ scanned: 2, total: 2, matches: 1 });
    expect(results).toEqual([{ root: "/work", name: "work", sessions: [{ path: "/one.jsonl", name: "one" }] }]);
    expect(fetchMock.mock.calls[0]?.[0]).toContain("q=power*xml");
  });
});
