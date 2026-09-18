import { describe, it, expect } from "vitest";
import { nearestHit, hitLineHeight, revealDelta } from "./search_geometry";
import rail from "./Rail.tsx?raw";

describe("search geometry regressions", () => {
  it("selects the nearest center even with overlapping 18px buttons", () => {
    const tops = Array.from({ length: 2000 }, (_, i) => 12 + i * 0.25);
    for (let i = 0; i < tops.length; i++) {
      expect(nearestHit(tops, tops[i] + 0.1)).toBe(i);
      expect(hitLineHeight(0.25, true)).toBeLessThan(0.25);
    }
    expect(nearestHit([], 20)).toBe(-1);
    expect(nearestHit([12, 16, 20], 17)).toBe(1);
  });
  it("reveals either edge without moving an already visible hit", () => {
    expect(revealDelta(200, 230, 0, 100)).toBe(142);
    expect(revealDelta(-40, -10, 0, 100)).toBe(-52);
    expect(revealDelta(30, 50, 0, 100)).toBe(0);
    expect(revealDelta(20, 200, 0, 100)).toBe(8);
    expect(revealDelta(700, 720, 100, 500)).toBe(232);
  });
  it("routes pointer events through nav coordinates, not child mouseenter", () => {
    const nav = rail.slice(rail.indexOf("ref={navRef}"));
    expect(nav).toContain("nearestHit(hitTops, y)");
    expect(nav).toContain("nearestHit(hitTops, e.clientY");
    expect(nav).not.toContain("onMouseEnter={() => enterHits(i)}");
    expect(nav).toContain("if (e.detail !== 0) return;");
    expect(nav).toContain("const lift = 0;");
  });
});
