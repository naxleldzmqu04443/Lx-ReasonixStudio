import { describe, expect, it } from "vitest";
import { imageAttachmentRefs, imageContextMenuLabel, imageContextMenuPosition, viewImageDetail } from "./ImagePreview";

describe("imageAttachmentRefs", () => {
  it("finds image attachment references without swallowing following prose", () => {
    expect(imageAttachmentRefs("@.reasonix/attachments/clipboard-1.png 这个是什么？")).toEqual([
      ".reasonix/attachments/clipboard-1.png",
    ]);
  });

  it("deduplicates references and accepts Windows separators", () => {
    expect(imageAttachmentRefs("@.reasonix\\attachments\\a.webp\n@.reasonix\\attachments\\a.webp")).toEqual([
      ".reasonix\\attachments\\a.webp",
    ]);
  });

  it("does not turn ordinary mentions into attachment previews", () => {
    expect(imageAttachmentRefs("mail me at @reasonix and inspect src/image.png")).toEqual([]);
  });
});

describe("viewImageDetail", () => {
  it("turns the raw tool receipt into the compact two-line facts", () => {
    expect(viewImageDetail("[image: image/png, 165x58] I:\\Images\\screen.png", "I:\\Images\\screen.png")).toEqual({
      name: "screen.png", format: "PNG", dimensions: "165 × 58",
    });
  });
});

describe("imageContextMenuPosition", () => {
	it("cancels interface zoom so the fixed menu opens at the pointer", () => {
		expect(imageContextMenuPosition(360, 240, { width: 1200, height: 800 }, 1.2)).toEqual({ x: 300, y: 200 });
	});

	it("clamps the menu inside the zoom-adjusted viewport", () => {
		expect(imageContextMenuPosition(1190, 790, { width: 1200, height: 800 }, 1.2)).toEqual({ x: 824, y: 542.6666666666667 });
	});
});

describe("imageContextMenuLabel", () => {
	it("keeps a quote failure local to the quote action", () => {
		expect([
			imageContextMenuLabel("quote", "quote-failed"),
			imageContextMenuLabel("image", "quote-failed"),
			imageContextMenuLabel("address", "quote-failed"),
		]).toEqual(["引用失败", "复制图片", "复制图片地址"]);
	});
});
