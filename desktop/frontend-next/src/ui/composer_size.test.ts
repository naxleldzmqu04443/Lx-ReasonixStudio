import { describe, expect, it } from "vitest";
import { clampComposerHeight, composerMaxHeight } from "./composer_size";

describe("composer height", () => {
  it("keeps the natural composer as the resize floor", () => {
    expect(clampComposerHeight(40, 118, 900)).toBe(118);
  });

  it("never grows beyond half of the viewport", () => {
    expect(composerMaxHeight(901)).toBe(450);
    expect(clampComposerHeight(900, 118, 901)).toBe(450);
  });

  it("still fits a viewport smaller than twice the natural height", () => {
    expect(clampComposerHeight(118, 118, 180)).toBe(90);
  });
});
