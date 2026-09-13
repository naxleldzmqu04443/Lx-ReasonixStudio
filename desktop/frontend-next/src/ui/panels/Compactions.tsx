import { t } from "../../i18n";
import { tokens } from "../../i18n/format";
import type { ContextBreakdown } from "../../port/port";

export function Compactions({ ctx }: { ctx: ContextBreakdown | null }) {
  if (!ctx) return null;
  return (
    <div className="block compact-stats" data-b="compactions">
      <div className="lbl">
        {t("会话压缩阈值")}
        <span className="c">{tokens(ctx.compactAt).replace(/k$/, "K")}</span>
      </div>
      <div className="lbl">
        {t("会话压缩次数")}
        <span className="c">{ctx.compactionCount || 0}</span>
      </div>
    </div>
  );
}
