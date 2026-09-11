import { t } from "../i18n";

export function CompatibilityToggle({
  expanded, configured, onClick,
}: {
  expanded: boolean; configured: number; onClick: () => void;
}) {
  return (
    <button className="compat-toggle" aria-expanded={expanded} onClick={onClick}>
      <svg className="compat-icon" viewBox="0 0 24 24" aria-hidden="true">
        <path d="M21 4h-7M10 4H3M21 12h-9M8 12H3M21 20h-5M12 20H3M14 2v4M8 10v4M16 18v4" />
      </svg>
      <span className="compat-copy">
        <strong>{t("兼容设置")}</strong>
        <small>{t("上下文、输出上限、推理协议、请求头与请求体")}</small>
      </span>
      <span className="compat-state">
        {configured > 0 ? t("已配置 {n} 项", { n: configured }) : t("使用默认值")}
      </span>
      <svg className="compat-chevron" viewBox="0 0 20 20" aria-hidden="true">
        <path d="m7 5 5 5-5 5" />
      </svg>
    </button>
  );
}
