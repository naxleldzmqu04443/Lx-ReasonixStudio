import { describe, expect, it } from "vitest";
import { shouldFollowTranscript, shouldReleaseTranscriptFollow } from "./transcript_follow";

const release = (overrides: Partial<Parameters<typeof shouldReleaseTranscriptFollow>[0]> = {}) =>
  shouldReleaseTranscriptFollow({
    movingUp: true,
    selfScrolling: false,
    pinned: true,
    quiet: false,
    distanceFromBottom: 120,
    running: true,
    recentGesture: false,
    ...overrides,
  });

describe("transcript bottom follow", () => {
  it("follows every transcript change while a live turn remains pinned", () => {
    expect(shouldFollowTranscript(true, true)).toBe(true);
  });

  it("does not follow after the reader deliberately leaves the bottom", () => {
    expect(shouldFollowTranscript(false, true)).toBe(false);
  });

  it("does not let idle layout changes pull the transcript around", () => {
    expect(shouldFollowTranscript(true, false)).toBe(false);
  });

  it("keeps the pin through an unprompted live layout correction", () => {
    expect(release()).toBe(false);
  });

  it("releases the pin for a recent user drag during a live turn", () => {
    expect(release({ recentGesture: true })).toBe(true);
  });

  it("retains the position fallback for idle browser navigation", () => {
    expect(release({ running: false })).toBe(true);
  });

  it("ignores movement made by follow itself or still inside the bottom margin", () => {
    expect(release({ selfScrolling: true, recentGesture: true })).toBe(false);
    expect(release({ distanceFromBottom: 48, recentGesture: true })).toBe(false);
  });
});
