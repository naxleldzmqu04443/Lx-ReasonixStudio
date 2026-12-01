import { useEffect, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { t } from "../i18n";

export interface ModelSettingsDraft {
  model: string;
  contextWindow: string;
  maxOutputTokens: string;
  customCompaction: boolean;
  compactionRatio: string;
  compactionEffort: string;
  vision: boolean;
}

// The global default from the kernel's agent.compact_ratio. A model that has
// not been given a ratio of its own shows this instead of a stale number.
const DEFAULT_COMPACTION_RATIO = 0.28;

// A model the source has no ladder row for yet still has to be configurable,
// so the widest vocabulary is offered rather than a menu with one entry.
const FALLBACK_EFFORT_LEVELS = ["disabled", "low", "medium", "high", "max"];

export function ProviderModelDialog({ initial, isNew, duplicate, visionLocked, efforts = [], busy = false, error = "", onClose, onApply, onDelete }: {
  initial: ModelSettingsDraft;
  isNew: boolean;
  duplicate: (model: string) => boolean;
  visionLocked: boolean;
  efforts?: string[];
  busy?: boolean;
  error?: string;
  onClose: () => void;
  onApply: (draft: ModelSettingsDraft) => void | Promise<void>;
  onDelete?: () => void;
}) {
  const [draft, setDraft] = useState(initial);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") onClose(); };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  const model = draft.model.trim();
  const context = draft.contextWindow.trim();
  const output = draft.maxOutputTokens.trim();
  const ratio = draft.compactionRatio.trim();
  const ratioValue = Number(ratio);
  const contextBad = context !== "" && (!Number.isInteger(Number(context)) || Number(context) < 1);
  const outputBad = output !== "" && (!Number.isInteger(Number(output)) || Number(output) < -1 || Number(output) === 0);
  const ratioBad = draft.customCompaction && (
    ratio === "" || !Number.isFinite(ratioValue) || ratioValue < 0.1 || ratioValue > 0.9
    || Math.abs(ratioValue * 100 - Math.round(ratioValue * 100)) > 1e-9
  );
  const shownRatio = !ratioBad && ratio !== "" ? ratioValue : DEFAULT_COMPACTION_RATIO;
  const declaredEfforts = efforts.filter((level) => level !== "auto");
  const effortLevels = declaredEfforts.length > 0 ? declaredEfforts : FALLBACK_EFFORT_LEVELS;
  const invalid = !model || (isNew && duplicate(model)) || contextBad || outputBad || ratioBad;

  return createPortal(
    <div className="pmodel-shade" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <section className="pmodel-dialog" role="dialog" aria-modal="true" aria-label={t(isNew ? "添加模型" : "模型设置")}>
        <header>
          <strong>{t(isNew ? "添加模型" : "模型设置")}</strong>
          <button type="button" aria-label={t("关闭")} onClick={onClose}>×</button>
        </header>
        <form onSubmit={(event) => { event.preventDefault(); if (!invalid) onApply({ ...draft, model }); }}>
          <label>
            <span>{t("模型 ID")}</span>
            <input autoFocus={isNew} value={draft.model} disabled={!isNew} spellCheck={false}
              placeholder="deepseek-v4-flash" onChange={(event) => setDraft({ ...draft, model: event.target.value })} />
            {isNew && model && duplicate(model) && <i data-error>{t("这个模型已经在列表里了。")}</i>}
          </label>
          <div className="pmodel-grid">
            <label>
              <span>{t("上下文窗口（tokens）")}</span>
              <input type="number" min={1} value={draft.contextWindow} placeholder={t("留空 = 继承来源设置")}
                onChange={(event) => setDraft({ ...draft, contextWindow: event.target.value })} />
              <i>{t("只覆盖这个模型的上下文上限。")}</i>
            </label>
            <label>
              <span>{t("最大输出 Tokens")}</span>
              <input type="number" min={-1} value={draft.maxOutputTokens} placeholder={t("留空 = 继承来源设置")}
                onChange={(event) => setDraft({ ...draft, maxOutputTokens: event.target.value })} />
              <i>{t("-1 表示不发送可选的输出上限。")}</i>
            </label>
          </div>
          <label className="pmodel-check">
            <input type="checkbox" checked={draft.customCompaction}
              onChange={(event) => {
                const checked = event.target.checked;
                setDraft((current) => ({
                  ...current,
                  customCompaction: checked,
                  // An empty value now unambiguously means inherit. This lets
                  // Save recover even if React batches the checkbox click.
                  compactionRatio: checked ? current.compactionRatio || String(DEFAULT_COMPACTION_RATIO) : "",
                }));
              }} />
            <span>
              <strong>{t("自定义压缩阈值")}</strong>
              <i>{t("勾选后这个模型覆盖全局阈值；不勾选时继承「自定义设置」里的值。")}</i>
            </span>
          </label>
          <div className="cratio pmodel-cratio" data-disabled={!draft.customCompaction || undefined}
            style={{ "--cratio": `${shownRatio * 100}%` } as CSSProperties}>
            <div className="cratio-hd">
              <span className="tx">
                <span className="lb">{t("压缩阈值（0.10–0.90）")}</span>
                <span className="ds">{t("保存连接后立即用于当前模型，并显示在右侧上下文面板。")}</span>
              </span>
              <input className="cratio-num" type="number" min={0.1} max={0.9} step={0.01}
                value={draft.compactionRatio} disabled={!draft.customCompaction} aria-invalid={ratioBad || undefined}
                onChange={(event) => {
                  const value = event.target.value;
                  setDraft((current) => ({ ...current, customCompaction: true, compactionRatio: value }));
                }}
                onBlur={() => !ratioBad && ratio !== "" &&
                  setDraft((current) => ({ ...current, customCompaction: true, compactionRatio: shownRatio.toFixed(2) }))} />
            </div>
            <div className="cratio-slide">
              <span className="cratio-track" />
              <span className="cratio-fill" />
              <span className="cratio-block" data-side="left" />
              <span className="cratio-block" data-side="right" />
              <span className="cratio-thumb" />
              <input type="range" min="0" max="1" step="0.01" value={shownRatio}
                disabled={!draft.customCompaction} aria-label={t("压缩阈值（0.10–0.90）")}
                onChange={(event) => {
                  const value = Math.min(0.9, Math.max(0.1, Number(event.target.value)));
                  setDraft((current) => ({ ...current, customCompaction: true, compactionRatio: value.toFixed(2) }));
                }} />
            </div>
            <div className="cratio-scale"><span>0</span><span>0.10</span><span>0.90</span><span>1</span></div>
            <div className="cratio-foot">
              <span>{t("灰色区间不可选，滑杆按完整 0–1 比例显示")}</span>
              <span className="current">{t("当前 {ratio} · {percent}%", {
                ratio: shownRatio.toFixed(2), percent: String(Math.round(shownRatio * 100)),
              })}</span>
            </div>
          </div>
          <label>
            <span>{t("压缩思考强度")}</span>
            <select value={draft.compactionEffort} onChange={(event) => setDraft({ ...draft, compactionEffort: event.target.value })}>
              <option value="">{t("默认（模型默认思考强度）")}</option>
              {effortLevels.map((level) => <option key={level} value={level}>{level}</option>)}
            </select>
            <i>{t("仅用于上下文压缩，回答继续使用原来的思考强度。")}</i>
          </label>
          <label className="pmodel-check" data-disabled={visionLocked || undefined}>
            <input type="checkbox" checked={!visionLocked && draft.vision} disabled={visionLocked}
              onChange={(event) => setDraft({ ...draft, vision: event.target.checked })} />
            <span><strong>{t("允许图片输入")}</strong><i>{t(visionLocked ? "这个协议明确不接受图片，不能在这里覆盖。" : "由你声明这个模型是否能接收图片。")}</i></span>
          </label>
          {error && <p className="why" role="alert">{error}</p>}
          <footer>
            {onDelete && <button type="button" className="act danger" disabled={busy} onClick={onDelete}>{t("删除模型")}</button>}
            <span />
            <button type="button" className="act" disabled={busy} onClick={onClose}>{t("取消")}</button>
            <button type="submit" className="act" data-primary disabled={invalid || busy}>{t(busy ? "保存中…" : isNew ? "添加" : "保存")}</button>
          </footer>
        </form>
      </section>
    </div>, document.body,
  );
}
