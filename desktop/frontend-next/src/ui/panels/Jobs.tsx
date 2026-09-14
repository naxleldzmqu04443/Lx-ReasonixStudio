import { useEffect, useState } from "react";
import { t } from "../../i18n";
import type { JobEntry } from "../../port/port";
import { railPopoverPosition, type RailPopoverPosition } from "./rail_popover";

export function Jobs({ jobs }: { jobs: JobEntry[] }) {
  const [, tick] = useState(0);

  useEffect(() => {
    if (!jobs.some((j) => j.status === "running")) return;
    const t = setInterval(() => tick((v) => v + 1), 1000);
    return () => clearInterval(t);
  }, [jobs]);

  return (
    <div className="block" data-b="jobs">
      <div className="lbl">
        {t("后台任务")}<span className="c">{jobs.length}</span>
      </div>
      <div className="jobs">
        {jobs.length === 0 && <span className="empty">{t("无")}</span>}
        {jobs.map((job) => <JobRow key={job.id} job={job} />)}
      </div>
    </div>
  );
}

function JobRow({ job }: { job: JobEntry }) {
  const [popover, setPopover] = useState<RailPopoverPosition>();
  const running = job.status === "running";
  const elapsed = `${Math.max(0, Math.floor((Date.now() - job.startedAt) / 1000))}s`;
  const place = (element: HTMLElement) => setPopover(railPopoverPosition(element.getBoundingClientRect(), 210));
  return (
    <div className="job-wrap" tabIndex={0} onMouseEnter={(event) => place(event.currentTarget)} onFocus={(event) => place(event.currentTarget)}>
      <div className="job" data-done={running ? undefined : ""}>
        <i
          className="pip"
          data-settled={running ? undefined : ""}
          style={running ? { background: "var(--net)", animation: "tick 1.6s ease-in-out infinite" } : undefined}
        />
        <span className="cmd">{job.label || job.id}</span>
        <span className="rt">{running ? elapsed : job.status}</span>
      </div>
      <div className="job-popover" role="dialog" data-place={popover?.place} style={popover ? { left: popover.left, top: popover.top } : undefined}>
        <div className="timer-pop-title">{job.fullLabel || job.label || job.id}</div>
        <div className="timer-pop-grid">
          <span>{t("任务 ID")}</span><b>{job.id}</b>
          <span>{t("类型")}</span><b>{job.kind}</b>
          <span>{t("状态")}</span><b>{running ? t("运行中") : job.status}</b>
          <span>{t("开始时间")}</span><b>{new Date(job.startedAt).toLocaleString()}</b>
          <span>{t("已运行")}</span><b>{elapsed}</b>
        </div>
      </div>
    </div>
  );
}
