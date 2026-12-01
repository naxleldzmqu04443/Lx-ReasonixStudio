import { describe, expect, it } from "vitest";
import { pairCheckpoints } from "./checkpoints";
import type { Item } from "./session";
import type { Checkpoint } from "../port/port";

describe("pairCheckpoints", () => {
  it("keeps earlier rewind points paired after a later turn was removed", () => {
    const items: Item[] = [
      { t: "user", id: "u1", text: "display text can differ", checkpointTurn: 3 },
      { t: "say", id: "a1", text: "answer", done: true },
      { t: "user", id: "u2", text: "second", checkpointTurn: 8 },
    ];
    const checkpoints: Checkpoint[] = [
      { turn: 3, prompt: "composed first prompt", files: 1 },
      { turn: 8, prompt: "second", files: 0 },
    ];

    const paired = pairCheckpoints(items, checkpoints);

    expect(paired.get("u1")?.turn).toBe(3);
    expect(paired.get("u2")?.turn).toBe(8);
  });

  it("still pairs a newly sent live card by prompt", () => {
    const items: Item[] = [
      { t: "user", id: "restored", text: "old", checkpointTurn: 2 },
      { t: "user", id: "live", text: "new" },
    ];
    const checkpoints: Checkpoint[] = [
      { turn: 2, prompt: "old", files: 0 },
      { turn: 4, prompt: "new", files: 0 },
    ];

    expect(pairCheckpoints(items, checkpoints).get("live")?.turn).toBe(4);
  });
});
