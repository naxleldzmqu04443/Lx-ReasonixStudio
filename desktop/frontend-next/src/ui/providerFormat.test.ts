import { describe, expect, it } from "vitest";
import { compactTokens, modelLimitSummary } from "./providerFormat";

describe("provider token labels", () => {
  it("uses one consistent K/M vocabulary", () => {
    expect(compactTokens(1000)).toBe("1K");
    expect(compactTokens(32000)).toBe("32K");
    expect(compactTokens(1_000_000)).toBe("1M");
  });

  it("labels output separately without ctx jargon", () => {
    expect(modelLimitSummary({ contextWindow: 1_000_000, maxOutputTokens: 64_000 })).toBe("1M · 输出 64K");
  });
});
