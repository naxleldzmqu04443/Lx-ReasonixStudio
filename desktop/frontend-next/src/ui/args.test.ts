import { describe, expect, it } from "vitest";
import { argValue, shortArgs } from "./args";

describe("shortArgs / argValue", () => {
  const longPath =
    "D:/BskMounted/daibaoye1-192.168.1.113/MTK8786/R7/operation/alps/vendor/mediatek/proprietary/packages/modules/Bluetooth/system/bta/dm/bta_dm_sec.cc";

  it("shortArgs cuts the headline value at 96 characters", () => {
    const brief = shortArgs(JSON.stringify({ path: longPath }));
    expect(brief).toHaveLength(96);
    expect(brief.endsWith("proprietary/pack")).toBe(true);
  });

  it("argValue returns the untruncated value for expansion", () => {
    expect(argValue(JSON.stringify({ path: longPath }))).toBe(longPath);
    expect(argValue(JSON.stringify({ path: longPath }))).toHaveLength(longPath.length);
  });

  it("argValue and shortArgs agree on the value that is not long enough to cut", () => {
    const raw = JSON.stringify({ path: "src/ui/args.ts" });
    expect(argValue(raw)).toBe(shortArgs(raw));
  });

  it("skips empty values and broken JSON objects like shortArgs does", () => {
    expect(argValue(JSON.stringify({ path: "" }))).toBe("");
    expect(argValue('{"path": "unterminated')).toBe("");
    expect(argValue("plain text beyond 96 chars ".repeat(4))).toBe("plain text beyond 96 chars ".repeat(4).replace(/\s+/g, " "));
    expect(argValue("plain text beyond 96 chars ".repeat(4))).toHaveLength(("plain text beyond 96 chars ".repeat(4)).length);
  });
});