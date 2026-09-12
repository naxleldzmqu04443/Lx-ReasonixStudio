import { useEffect, useState, type CSSProperties } from "react";
import { t } from "../i18n";
import { reason } from "../i18n/kernel";
import type { AgentPort } from "../port/port";

const MIN_RATIO = 0.1;
const MAX_RATIO = 0.9;

const parseRatio = (text: string) => {
  const value = Number(text);
  if (text.trim() === "" || !Number.isFinite(value) || value < MIN_RATIO || value > MAX_RATIO) return null;
  if (Math.abs(value * 100 - Math.round(value * 100)) > 1e-9) return null;
  return Math.round(value * 100) / 100;
};

const clampRatio = (value: number) => Math.min(MAX_RATIO, Math.max(MIN_RATIO, Math.round(value * 100) / 100));

export function CompactionRatio({ port, onChanged }: { port: AgentPort; onChanged: () => void }) {
  const [saved, setSaved] = useState<number | null>(null);
  const [draft, setDraft] = useState("0.85");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState(false);

  useEffect(() => {
    port.compactionRatio()
      .then((box) => {
        setSaved(box.ratio);
        setDraft(box.ratio.toFixed(2));
      })
      .catch((e) => setError(reason(e)));
  }, [port]);

  const value = parseRatio(draft);
  const shown = value ?? saved ?? 0.85;
  const dirty = value !== null && saved !== null && Math.abs(value - saved) > 1e-9;

  const save = async () => {
    if (value === null || !dirty) return;
    setBusy(true);
    setError("");
    setDone(false);
    try {
      const box = await port.saveCompactionRatio(value);
      setSaved(box.ratio);
      setDraft(box.ratio.toFixed(2));
      setDone(true);
      onChanged();
    } catch (e) {
      setError(reason(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="cratio" style={{ "--cratio": `${shown * 100}%` } as CSSProperties}>
      <div className="cratio-hd">
        <span className="tx">
          <span className="lb">{t("上下文压缩阈值")}</span>
          <span className="ds">{t("上下文使用比例达到该值时自动压缩。可设置 0.10–0.90，支持两位小数。保存后从下一轮请求起生效。")}</span>
        </span>
        <input
          className="cratio-num"
          type="number"
          min={MIN_RATIO}
          max={MAX_RATIO}
          step="0.01"
          value={draft}
          disabled={busy}
          aria-label={t("上下文压缩阈值")}
          aria-invalid={value === null}
          onChange={(e) => {
            setDraft(e.target.value);
            setDone(false);
            setError("");
          }}
          onBlur={() => value !== null && setDraft(value.toFixed(2))}
        />
      </div>
      <div className="cratio-slide">
        <span className="cratio-track" />
        <span className="cratio-fill" />
        <span className="cratio-block" data-side="left" />
        <span className="cratio-block" data-side="right" />
        <span className="cratio-thumb" />
        <input
          type="range"
          min="0"
          max="1"
          step="0.01"
          value={shown}
          disabled={busy || saved === null}
          aria-label={t("上下文压缩阈值")}
          onChange={(e) => {
            setDraft(clampRatio(Number(e.target.value)).toFixed(2));
            setDone(false);
            setError("");
          }}
        />
      </div>
      <div className="cratio-scale"><span>0</span><span>0.10</span><span>0.90</span><span>1</span></div>
      <div className="cratio-foot">
        <span>{t("灰色区间不可选，滑杆按完整 0–1 比例显示")}</span>
        <span className="current">{t("当前 {ratio} · {percent}%", { ratio: shown.toFixed(2), percent: String(Math.round(shown * 100)) })}</span>
      </div>
      <div className="cratio-actions">
        <span className="cratio-note" data-state={error ? "bad" : done ? "ok" : undefined}>
          {error || (value === null ? t("请输入 0.10–0.90 之间、最多两位小数的数值。") : done ? t("已保存，新阈值将在下一轮请求前生效。") : "")}
        </span>
        <button className="act" data-primary disabled={busy || !dirty || value === null} onClick={() => void save()}>
          {busy ? t("保存中…") : t("保存")}
        </button>
      </div>
    </div>
  );
}
