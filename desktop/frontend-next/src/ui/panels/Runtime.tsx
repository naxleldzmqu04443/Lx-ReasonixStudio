import { t } from "../../i18n";

export function runtimeClock(milliseconds: number): string {
  const total = Math.max(0, Math.floor(milliseconds / 1000));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  return [hours, minutes, seconds].map((part) => String(part).padStart(2, "0")).join(":");
}

export function Runtime({ milliseconds, requests }: { milliseconds: number; requests: number }) {
  return (
    <div className="block runtime-stat" data-b="runtime">
      <div className="lbl">
        {t("运行时间")}
        <span className="c">{runtimeClock(milliseconds)}</span>
      </div>
      <div className="lbl">
        {t("会话请求次数")}
        <span className="c">{requests || 0}</span>
      </div>
    </div>
  );
}
