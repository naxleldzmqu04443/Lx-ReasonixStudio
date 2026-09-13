import { describe, expect, it } from "vitest";
import { runtimeClock } from "./Runtime";

describe("runtimeClock", () => {
  it("formats cumulative session work as HH:mm:ss", () => {
    expect(runtimeClock(0)).toBe("00:00:00");
    expect(runtimeClock(12_345)).toBe("00:00:12");
    expect(runtimeClock(3_723_999)).toBe("01:02:03");
  });

  it("keeps accumulating beyond one day", () => {
    expect(runtimeClock(37 * 3_600_000 + 15 * 60_000 + 8_000)).toBe("37:15:08");
  });
});
