import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { t } from "../i18n";

export interface ModelSettingsDraft {
  model: string;
  contextWindow: string;
  maxOutputTokens: string;
  vision: boolean;
}

export function ProviderModelDialog({ initial, isNew, duplicate, visionLocked, onClose, onApply, onDelete }: {
  initial: ModelSettingsDraft;
  isNew: boolean;
  duplicate: (model: string) => boolean;
  visionLocked: boolean;
  onClose: () => void;
  onApply: (draft: ModelSettingsDraft) => void;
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
  const contextBad = context !== "" && (!Number.isInteger(Number(context)) || Number(context) < 1);
  const outputBad = output !== "" && (!Number.isInteger(Number(output)) || Number(output) < -1 || Number(output) === 0);
  const invalid = !model || (isNew && duplicate(model)) || contextBad || outputBad;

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
          <label className="pmodel-check" data-disabled={visionLocked || undefined}>
            <input type="checkbox" checked={!visionLocked && draft.vision} disabled={visionLocked}
              onChange={(event) => setDraft({ ...draft, vision: event.target.checked })} />
            <span><strong>{t("允许图片输入")}</strong><i>{t(visionLocked ? "这个协议明确不接受图片，不能在这里覆盖。" : "由你声明这个模型是否能接收图片。")}</i></span>
          </label>
          <footer>
            {onDelete && <button type="button" className="act danger" onClick={onDelete}>{t("删除模型")}</button>}
            <span />
            <button type="button" className="act" onClick={onClose}>{t("取消")}</button>
            <button type="submit" className="act" data-primary disabled={invalid}>{t(isNew ? "添加" : "保存")}</button>
          </footer>
        </form>
      </section>
    </div>, document.body,
  );
}
