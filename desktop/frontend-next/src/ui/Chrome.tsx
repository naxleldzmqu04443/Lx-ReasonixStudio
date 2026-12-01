import { useEffect, useState } from "react";
import { t } from "../i18n";
import type { AccountState, AgentPort, HistoryMessage, Preset, SessionStatus, WorkspaceInfo } from "../port/port";
import { WindowControls, zoomOnTitleBar } from "./WindowControls";

const PRESETS: [Preset, string][] = [
  ["balanced", "均衡"],
  ["delivery", "交付"],
];

const THEMES = ["auto", "light", "dark"];
const THEME_LB: Record<string, string> = { auto: "跟随系统", light: "浅色", dark: "深色" };

const base = (p: string) => p.replace(/[/\\]+$/, "").split(/[/\\]/).pop() || p;
// The filename is a timestamp and a model ref — true, and useless to read. The
// title from /sessions is always present once the turn is on disk: a generated
// one when it is ready, the first message truncated until then.
const sessionName = (title?: string, p?: string) =>
  title?.trim() || (p ? base(p).replace(/\.jsonl$/, "") : t("新会话"));

// 导出的 markdown 是一份可读的对话，不是机器流水：system 折掉，工具调用
// 压成一行引用，user/assistant 全文按序排列。/history 是重启重建会话用的
// 同一份数据 —— 导出的就是磁盘上真实的内容。
function sessionMarkdown(name: string, msgs: HistoryMessage[]): string {
  const out: string[] = [`# ${name}`, ""];
  for (const m of msgs) {
    if (m.role === "system") continue;
    if (m.role === "tool") {
      const who = m.toolName || "tool";
      const brief = (m.content || "").trim().replace(/\s+/g, " ").slice(0, 200);
      out.push(`> ${who}${brief ? `: ${brief}` : ""}`, "");
      continue;
    }
    out.push(m.role === "user" ? "## 用户" : "## 助手", "", m.content.trim(), "");
    if (m.role === "user" && m.images) out.push(`> (${m.images} image${m.images > 1 ? "s" : ""})`, "");
  }
  return out.join("\n");
}

interface Props {
  // Null while the window has no pane: the chrome still draws, and the few
  // controls that need a session simply do nothing until one is focused.
  port: AgentPort | null;
  status: SessionStatus | null;
  title?: string;
  // This path belongs to the same runtime as port. Do not infer it from the
  // asynchronously reported status or an export can inherit the previous tab.
  sessionPath?: string;
  steer: number;
  theme: string;
  onTheme: (t: string) => void;
  onSettings: (section?: string) => void;
  account: AccountState | null;
  onChanged: () => void;
  // 顶栏的搜索按钮与 Ctrl+F 同一条脉冲：谁聚焦，谁的轨道弹搜索条。
  onFind: () => void;
  browserEnabled: boolean;
  browserOpen: boolean;
  onBrowser: () => void;
}

export function Chrome({ port, status, title, sessionPath, steer, theme, onTheme, onSettings, onChanged, account, onFind, browserEnabled, browserOpen, onBrowser }: Props) {
  const root = status?.workspaceRoot || status?.cwd || "";
  const project = root ? base(root) : "—";
  // Only for the "隔离" tag: the folder list and the switch itself moved to the
  // sidebar, where adding one and opening one are the same gesture.
  const [ws, setWs] = useState<WorkspaceInfo | null>(null);
  useEffect(() => {
    if (!port) {
      setWs(null);
      return;
    }
    port.workspaces().then(setWs).catch(() => setWs(null));
  }, [port, root]);

  // 导出会话：SaveText 弹保存框，写到用户选的位置。取消（空路径）是一个
  // 回答，不是错误 —— 按钮不为它变绿。
  const [savedAt, setSavedAt] = useState(false);
  const exportSession = () => {
    if (!port || savedAt) return;
    const name = (sessionName(title, sessionPath) || "session").replace(/[\/:*?"<>|]+/g, "_");
    port.history()
      .then((msgs) => port.saveText(`${name}.md`, sessionMarkdown(name, msgs)))
      .then((to) => {
        if (!to) return;
        setSavedAt(true);
        setTimeout(() => setSavedAt(false), 1600);
      })
      .catch(() => undefined);
  };

  return (
    <div className="chrome" onDoubleClick={zoomOnTitleBar}>
      <span className="brand" role="img" aria-label="Reasonix" />

      <div className="crumb">
        <span className="crumb-proj" title={root}>
          {project}
        </span>
        <span className="isolab" hidden={!ws?.isolated}>
          {t("隔离")}
        </span>
        <span className="crumbsep">/</span>
        <b title={sessionPath}>{sessionName(title, sessionPath)}</b>
        <span className="crumbsep">·</span>
        <span className="goal">{status?.goal || t("交待一个任务")}</span>
      </div>

      <span className="badge" hidden={steer === 0}>
        {t("插话待送达")} <b>{steer}</b>
      </span>

      <div className="r">
        {/* 会话工具在执行设定的左边，中间留一道边距：这是一组动作，不是
            同一档位的第二个选项 —— 视觉上分开，才不会读成「均衡/交付」
            的延续。提示用 CSS 泡不用原生 title：WebView2 下 title 又慢
            又不听话，动作键的提示要即指即现。 */}
        <div className="qtools" role="group" aria-label={t("会话工具")}>
          <button
            disabled={!port || !browserEnabled}
            aria-label={t("打开内置浏览器")}
            data-tip={browserEnabled ? t("打开内置浏览器") : t("内置浏览器未启用")}
            data-on={browserOpen ? "" : undefined}
            onClick={onBrowser}
          >
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <circle cx="8" cy="8" r="5.4" />
              <path d="M2.8 8h10.4M8 2.6c1.7 1.5 2.6 3.3 2.6 5.4S9.7 11.9 8 13.4M8 2.6C6.3 4.1 5.4 5.9 5.4 8s.9 3.9 2.6 5.4" />
            </svg>
          </button>
          <button
            disabled={!port}
            aria-label={t("导出会话")}
            data-tip={t("导出会话到 MarkDown")}
            data-saved={savedAt ? "" : undefined}
            onClick={exportSession}
          >
            {savedAt ? (
              <svg viewBox="0 0 16 16" aria-hidden="true">
                <path d="M3.2 8.6 6.6 12 12.8 4.4" />
              </svg>
            ) : (
              <svg viewBox="0 0 16 16" aria-hidden="true">
                <path d="M8 2.4v8M5 7.6l3 3 3-3M3.2 12.8h9.6" />
              </svg>
            )}
          </button>
          <button disabled={!port} aria-label={t("查找")} data-tip={t("会话内查找　Ctrl+F")} onClick={onFind}>
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <circle cx="7" cy="7" r="3.8" />
              <path d="M10.1 10.1 13.4 13.4" />
            </svg>
          </button>
        </div>
        <div className="themer" role="group" aria-label={t("执行设定")}>
          {PRESETS.map(([id, lb]) => (
            <button
              key={id}
              aria-pressed={status?.preset === id}
              onClick={() => void port?.setPreset(id).then(onChanged)}
            >
              {t(lb)}
            </button>
          ))}
        </div>
        {/* Identity sits where every app puts it, but signed out it stays an
            outline in the icon cluster: an entry point, not a pitch. Reasonix
            runs fine without an account and must not imply otherwise. */}
        <button
          className="thbtn acct-btn"
          data-on={account?.signedIn ? "" : undefined}
          onClick={() => onSettings("account")}
          aria-label={account?.signedIn ? t("账号：{name}", { name: account.user?.label ?? "" }) : t("登录")}
          title={account?.signedIn ? `${account.user?.label ?? ""} <${account.user?.email ?? ""}>` : t("登录（社区与崩溃跟进，不影响使用）")}
        >
          {account?.signedIn && account.user?.label ? (
            <span className="ini" aria-hidden="true">
              {[...account.user.label][0]?.toUpperCase()}
            </span>
          ) : (
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <circle cx="8" cy="5.6" r="2.6" />
              <path d="M3.2 13.4a4.8 4.8 0 0 1 9.6 0" />
            </svg>
          )}
        </button>
        {/* Same class as the theme toggle on purpose: settings belongs in the
            icon cluster's weight class, not competing with the preset control. */}
        <button className="thbtn" onClick={() => onSettings()} aria-label={t("设置")} title={t("设置　⌘,")}>
          <svg viewBox="0 0 16 16" aria-hidden="true">
            <path d="M8 5.9a2.1 2.1 0 1 0 0 4.2 2.1 2.1 0 0 0 0-4.2" />
            <path d="M12.7 9.8a1 1 0 0 0 .2 1.1l.04.04a1.2 1.2 0 1 1-1.7 1.7l-.04-.04a1 1 0 0 0-1.1-.2 1 1 0 0 0-.6.9v.11a1.2 1.2 0 1 1-2.4 0v-.06a1 1 0 0 0-.65-.9 1 1 0 0 0-1.1.2l-.04.04a1.2 1.2 0 1 1-1.7-1.7l.04-.04a1 1 0 0 0 .2-1.1 1 1 0 0 0-.9-.6h-.11a1.2 1.2 0 0 1 0-2.4h.06a1 1 0 0 0 .9-.65 1 1 0 0 0-.2-1.1l-.04-.04a1.2 1.2 0 1 1 1.7-1.7l.04.04a1 1 0 0 0 1.1.2h.05a1 1 0 0 0 .6-.9v-.11a1.2 1.2 0 1 1 2.4 0v.06a1 1 0 0 0 .6.9 1 1 0 0 0 1.1-.2l.04-.04a1.2 1.2 0 1 1 1.7 1.7l-.04.04a1 1 0 0 0-.2 1.1v.05a1 1 0 0 0 .9.6h.11a1.2 1.2 0 0 1 0 2.4h-.06a1 1 0 0 0-.9.6" />
          </svg>
        </button>
        <button
          className="thbtn"
          data-th={theme}
          aria-label={t("主题")}
          title={t("主题：{name}", { name: t(THEME_LB[theme]) })}
          onClick={() => onTheme(THEMES[(THEMES.indexOf(theme) + 1) % THEMES.length])}
        >
          <svg viewBox="0 0 16 16" aria-hidden="true">
            <path className="t-auto" d="M8 2.4a5.6 5.6 0 1 0 0 11.2 5.6 5.6 0 0 0 0-11.2" />
            <path className="t-auto t-half" d="M8 2.4v11.2a5.6 5.6 0 0 0 0-11.2Z" />
            <path
              className="t-light"
              d="M8 5.2a2.8 2.8 0 1 0 0 5.6 2.8 2.8 0 0 0 0-5.6M8 1.6v1.5M8 12.9v1.5M2.4 8H3.9M12.1 8h1.5M4.1 4.1l1 1M10.9 10.9l1 1M11.9 4.1l-1 1M5.1 10.9l-1 1"
            />
            <path className="t-dark" d="M13 9.6A5.6 5.6 0 0 1 6.4 3a5.6 5.6 0 1 0 6.6 6.6Z" />
          </svg>
        </button>
        <WindowControls />
      </div>
    </div>
  );
}
