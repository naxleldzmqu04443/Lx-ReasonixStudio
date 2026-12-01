import { describe, expect, it } from "vitest";
import { pointerGestureSelectedText, selectionIsActive } from "./ToolCard";

describe("selectionIsActive", () => {
  it("keeps expanded arguments open while text is selected", () => {
    expect(selectionIsActive({ isCollapsed: false })).toBe(true);
  });

  it("allows an ordinary click to toggle arguments", () => {
    expect(selectionIsActive({ isCollapsed: true })).toBe(false);
    expect(selectionIsActive(null)).toBe(false);
  });
});

describe("pointerGestureSelectedText", () => {
  it("keeps a normal click responsive", () => {
    expect(pointerGestureSelectedText({ x: 10, y: 10 }, { x: 12, y: 11 }, { isCollapsed: true })).toBe(false);
  });

  it("recognizes a drag even when the browser has already collapsed selection", () => {
    expect(pointerGestureSelectedText({ x: 10, y: 10 }, { x: 24, y: 10 }, { isCollapsed: true })).toBe(true);
  });

  it("recognizes a keyboard or pointer selection without movement", () => {
    expect(pointerGestureSelectedText({ x: 10, y: 10 }, { x: 10, y: 10 }, { isCollapsed: false })).toBe(true);
  });
});
