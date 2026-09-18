/**
 * Search/navigation diagnostics for the debug desktop build.
 *
 * Keep this deliberately independent of the host bridge: WebView2 console output
 * is useful when attached, while the small localStorage ring survives a restart
 * and can be copied out when the host does not forward renderer console lines.
 */
const KEY = "rx-find-debug-v1";
const MAX = 1200;
let seq = 0;

export type FindDebugFields = Record<string, unknown>;

function preview(value: unknown): unknown {
  if (typeof value !== "string") return value;
  return value.length > 160 ? `${value.slice(0, 157)}...` : value;
}

export function findDebug(event: string, fields: FindDebugFields = {}): { seq: number; ts: string } {
  const entry = {
    seq: ++seq,
    ts: new Date().toISOString(),
    event,
    ...Object.fromEntries(Object.entries(fields).map(([k, v]) => [k, preview(v)])),
  };
  const line = `[reasonix-find] ${JSON.stringify(entry)}`;
  // Keep the diagnostic non-invasive: logging must never break search navigation.
  try { console.info(line); } catch { /* WebView console can be unavailable in tests. */ }
  try {
    if (typeof localStorage !== "undefined") {
      const old = JSON.parse(localStorage.getItem(KEY) ?? "[]");
      const rows = Array.isArray(old) ? old : [];
      rows.push(entry);
      localStorage.setItem(KEY, JSON.stringify(rows.slice(-MAX)));
    }
  } catch { /* Storage can be disabled or full; console output remains available. */ }
  return { seq: entry.seq, ts: entry.ts };
}

export function findDebugClear(): void {
  try { localStorage.removeItem(KEY); } catch { /* best effort */ }
}