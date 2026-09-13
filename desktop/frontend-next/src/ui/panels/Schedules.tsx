import { useCallback, useEffect, useState } from "react";
import { t } from "../../i18n";
import type { AgentPort, ScheduleEntry, ScheduleSnapshot } from "../../port/port";
import { railPopoverPosition, type RailPopoverPosition } from "./rail_popover";

const EMPTY: ScheduleSnapshot = { enabled: true, items: [] };

export function Schedules({ port }: { port: AgentPort }) {
  const [snapshot, setSnapshot] = useState(EMPTY);
  const [, tick] = useState(0);

  const refresh = useCallback(() => {
    port.schedules().then(setSnapshot).catch(() => undefined);
  }, [port]);

  useEffect(() => {
    refresh();
    const poll = window.setInterval(refresh, 1500);
    const clock = window.setInterval(() => tick((value) => value + 1), 1000);
    return () => { window.clearInterval(poll); window.clearInterval(clock); };
  }, [refresh]);

  if (!snapshot.enabled && snapshot.items.length === 0) return null;
  const stop = (id: string) => port.deleteSchedule(id).then(refresh).catch(() => undefined);
  const stopAll = () => port.clearSchedules().then(refresh).catch(() => undefined);

  return (
    <div className="block timer-block" data-b="schedules">
      <div className="lbl timer-hd">
        <span>{t("定时器")}</span>
        <span className="timer-head-actions">
          {snapshot.items.length > 0 && <button className="timer-stop-all" onClick={stopAll} title={t("停止所有定时器")}>■ {t("停止全部")}</button>}
          <span className="c">{snapshot.items.length}</span>
        </span>
      </div>
      {snapshot.error && <div className="timer-error">{snapshot.error}</div>}
      <div className="timers">
        {snapshot.items.length === 0 && <span className="empty">{snapshot.enabled ? t("无") : t("已暂停")}</span>}
        {snapshot.items.map((item) => <TimerRow key={item.id} item={item} onStop={() => stop(item.id)} />)}
      </div>
    </div>
  );
}

function TimerRow({ item, onStop }: { item: ScheduleEntry; onStop: () => void }) {
  const next = new Date(item.nextAt);
  const [popover, setPopover] = useState<RailPopoverPosition>();
  const place = (element: HTMLElement) => setPopover(railPopoverPosition(element.getBoundingClientRect(), 238));
  return (
    <div className="timer-wrap" tabIndex={0} onMouseEnter={(event) => place(event.currentTarget)} onFocus={(event) => place(event.currentTarget)}>
      <div className="timer-row">
        <i className="pip" />
        <span className="timer-prompt">{item.prompt}</span>
        <span className="timer-remaining">{remaining(next)}</span>
      </div>
      <div className="timer-popover" role="dialog" data-place={popover?.place} style={popover ? { left: popover.left, top: popover.top } : undefined}>
        <div className="timer-pop-title">{item.prompt}</div>
        <div className="timer-pop-grid">
          <span>{t("类型")}</span><b>{kindLabel(item)}</b>
          <span>{t("下次触发")}</span><b>{next.toLocaleString()}</b>
          <span>{t("创建时间")}</span><b>{new Date(item.createdAt).toLocaleString()}</b>
          <span>{t("会话")}</span><b>{t("当前会话")}</b>
        </div>
        <button onClick={onStop}>■ {t("停止这个定时器")}</button>
      </div>
    </div>
  );
}

function remaining(next: Date): string {
  const seconds = Math.max(0, Math.ceil((next.getTime() - Date.now()) / 1000));
  if (seconds < 60) return `${seconds}s`;
  if (seconds < 3600) return `${Math.ceil(seconds / 60)}m`;
  if (seconds < 86400) return `${Math.ceil(seconds / 3600)}h`;
  return `${Math.ceil(seconds / 86400)}d`;
}

function kindLabel(item: ScheduleEntry): string {
  if (item.kind === "every") return `${t("重复")} · ${Math.round((item.everySeconds ?? 0) / 60)}m`;
  if (item.kind === "after") return `${t("一次性")} · ${Math.round((item.afterSeconds ?? 0) / 60)}m`;
  return t("指定时间");
}
