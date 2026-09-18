import { t } from "../i18n";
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
    values.push(limit.maxOutputTokens === -1
      ? t("输出不限")
      : t("输出 {tokens}", { tokens: compactTokens(limit.maxOutputTokens) }));
  }
  if (limit?.compactRatio) {
    values.push(t("压缩 {percent}%", { percent: String(Math.round(limit.compactRatio * 100)) }));
  }
  return values.join(" · ");
}

function trimDecimal(value: number): string {
  return Number.isInteger(value) ? String(value) : value.toFixed(1).replace(/\.0$/, "");
}
