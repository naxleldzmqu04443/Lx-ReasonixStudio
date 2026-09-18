// Match the drawn rail centers, not overlapping button hit boxes.
export function nearestHit(tops: readonly number[], y: number): number {
  let best = -1;
  let distance = Infinity;
  tops.forEach((top, i) => {
    const d = Math.abs(top - y);
    if (d < distance) { best = i; distance = d; }
  });
  return best;
}

// Keep subpixel gaps even when thousands of results share a short rail.
export function hitLineHeight(gap: number, active: boolean): number {
  return Math.max(0, Math.min(active ? 7 : 4, gap * 0.65));
}

// Case-insensitive split for the peek bubble: matched spans render as
// <b data-hl> so the eye lands on the needle without reading the context.
export interface Segment { text: string; hit: boolean }
export function highlightSegments(text: string, needle: string): Segment[] {
  const n = needle.trim().toLocaleLowerCase();
  if (!n) return [{ text, hit: false }];
  const low = text.toLocaleLowerCase();
  const out: Segment[] = [];
  let cursor = 0;
  for (let at = low.indexOf(n); at >= 0; at = low.indexOf(n, cursor)) {
    if (at > cursor) out.push({ text: text.slice(cursor, at), hit: false });
    out.push({ text: text.slice(at, at + n.length), hit: true });
    cursor = at + n.length;
  }
  if (cursor < text.length) out.push({ text: text.slice(cursor), hit: false });
  return out.length > 0 ? out : [{ text, hit: false }];
}

// Minimal movement; already-visible text must not shift on another jump.
export function revealDelta(start: number, end: number, low: number, high: number): number {
  const pad = Math.min(12, Math.max(0, (high - low) / 4));
  if (start < low + pad || end - start > high - low - 2 * pad) return start - low - pad;
  if (end > high - pad) return end - high + pad;
  return 0;
}
