import { describe, expect, it } from "vitest";
import { railPopoverPosition } from "./rail_popover";

describe("railPopoverPosition", () => {
  it("opens to the left of the right rail", () => {
    expect(railPopoverPosition({ left: 900, right: 1100, top: 300 } as DOMRect, 220, { width: 1200, height: 800 }, 1))
      .toEqual({ left: 580, top: 290, place: "left" });
  });

  it("falls back to the right and stays within a small viewport", () => {
    expect(railPopoverPosition({ left: 12, right: 250, top: 590 } as DOMRect, 220, { width: 640, height: 640 }, 1))
      .toEqual({ left: 260, top: 412, place: "right" });
  });
});
