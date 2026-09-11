import type { ProviderModelLimits } from "../port/port";

export function compactTokens(value: number): string {
  if (!Number.isFinite(value)) return "";
  const abs = Math.abs(value);
  if (abs >= 1_000_000) return `${trimDecimal(value / 1_000_000)}M`;
  if (abs >= 1_000) return `${trimDecimal(value / 1_000)}K`;
  return String(value);
}

export function modelLimitSummary(limit?: ProviderModelLimits, inherited = 0): string {
  const values: string[] = [];
  const context = limit?.contextWindow || inherited;
  if (context) values.push(compactTokens(context));
  if (limit?.maxOutputTokens) {
    values.push(limit.maxOutputTokens === -1 ? "输出不限" : `输出 ${compactTokens(limit.maxOutputTokens)}`);
  }
  return values.join(" · ");
}

function trimDecimal(value: number): string {
  return Number.isInteger(value) ? String(value) : value.toFixed(1).replace(/\.0$/, "");
}
