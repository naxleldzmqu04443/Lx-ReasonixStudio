import { Fragment, memo, useEffect, useRef, useState } from "react";
import { t } from "../i18n";
import type { HubPort, RuntimeView, SessionSearchProgress, TreeSession, TreeWorkspace } from "../port/hub";
import type { Adder } from "./addws";

const parentOf = (root: string) => root.replace(/[/\\]+$/, "").split(/[/\\]/).slice(-2, -1)[0] ?? "";

interface Props {
  hub: HubPort;
  tree: TreeWorkspace[];
  runtimes: RuntimeView[];
  active: string;
  // Collapsed workspaces are the window's own state, not the kernel's, so the
  // sidebar keeps them here rather than asking for them back every reload.
  folded: Set<string>;
  onFold: (root: string, folded: boolean) => void;
  reload: () => Promise<void>;
  onOpen: (req: { root?: string; sessionPath?: string }) => Promise<void>;
  onFocus: (id: string) => void;
  onClose: (ids: string[]) => Promise<void>;
  // Which of these panes are mid-turn. A callback rather than a prop: run state
  // changes constantly and this is only ever asked at confirmation time.
  liveIds: (ids: string[]) => string[];
  // Panes that are doing work or hold an unsent draft. Unlike liveIds this is
  // display state, so it is subscribed and repaints the workspace pip.
  attentionIds: Set<string>;
  // Running is a blue pulse; unread completion is a steady green. Keeping the
  // two sets separate prevents one workspace from saying two different things
  // about the same active task.
  runningIds: Set<string>;
  unreadIds: Set<string>;
  sentIds: Set<string>;
  onRename: (path: string, title: string) => void;
  onError: (e: unknown) => void;
  // 打开项目这个动作归 App —— 首启那条横幅按的是同一个它。
  adder: Adder;
}

const INITIAL_SESSIONS = 5;
const SESSION_STEP = 10;

interface SessionTip {
  key: string;
  title: string;
  time: string;
  top: number;
  left: number;
}

const SESSION_TIP_WIDTH = 360;
const SESSION_TIP_HEIGHT = 112;

export function sessionTipPosition(
  rect: Pick<DOMRect, "left" | "right" | "top">,
  viewport: { width: number; height: number },
  zoom: number,
): { left: number; top: number } {
  const scale = Number.isFinite(zoom) && zoom > 0 ? zoom : 1;
  const leftEdge = rect.left / scale;
  const rightEdge = rect.right / scale;
  const topEdge = rect.top / scale;
  const viewWidth = viewport.width / scale;
  const viewHeight = viewport.height / scale;
  return {
    left: rightEdge + SESSION_TIP_WIDTH + 16 <= viewWidth ? rightEdge + 8 : Math.max(8, leftEdge - SESSION_TIP_WIDTH - 8),
    top: Math.max(8, Math.min(topEdge, viewHeight - SESSION_TIP_HEIGHT)),
  };
}

function DeleteGlyph() {
  return (
    <svg viewBox="0 0 16 16" aria-hidden="true">
      <path d="m4 4 8 8M12 4l-8 8" />
    </svg>
  );
}

export function nextSessionLimit(current: number, total: number): number {
  if (total <= current) return INITIAL_SESSIONS;
  if (current <= INITIAL_SESSIONS) return Math.min(total, INITIAL_SESSIONS + SESSION_STEP);
  return total;
}

export function sessionTime(updatedAt?: number): string {
  if (!updatedAt) return t("时间未知");
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(updatedAt));
}

function sessionMoreLabel(current: number, total: number): string {
  if (total <= current) return t("收起到 5 个");
  if (current <= INITIAL_SESSIONS) return t("再显示 {n} 个", { n: Math.min(SESSION_STEP, total - current) });
  return t("显示全部（剩余 {n} 个）", { n: total - current });
}

// A runtime has no session path until its first message is written. Keep that
// real, open pane visible in the workspace tree instead of making the selected
// conversation look detached from the sidebar. The runtime-id guard covers the
// short hand-off where the refreshed tree already owns it before /runtimes has
// returned its new path.
export function draftRuntimesForWorkspace(
  root: string,
  runtimes: RuntimeView[],
  sessions: TreeSession[],
): RuntimeView[] {
  const boundRuntimeIds = new Set<string>();
  const collect = (items: TreeSession[]) => {
    for (const session of items) {
      if (session.runtimeId) boundRuntimeIds.add(session.runtimeId);
      if (session.copies?.length) collect(session.copies);
    }
  };
  collect(sessions);
  return runtimes.filter((rt) => rt.root === root && !rt.sessionPath && !boundRuntimeIds.has(rt.id));
}

// Opening a search hit refreshes the ordinary workspace tree because that
// transcript now owns a runtime. Keep the filtered result list and only copy
// its live binding across; repeating the full content search here makes one
// click look like a second search and can rescan every transcript.
export function syncSearchTreeState(results: TreeWorkspace[], current: TreeWorkspace[]): TreeWorkspace[] {
  const workspaces = new Map(current.map((workspace) => [workspace.root, workspace]));
  return results.map((workspace) => {
    const liveWorkspace = workspaces.get(workspace.root);
    if (!liveWorkspace) return workspace;
    const sessions = new Map<string, TreeSession>();
    const collect = (items: TreeSession[]) => {
      for (const session of items) {
        sessions.set(session.path, session);
        if (session.copies?.length) collect(session.copies);
      }
    };
    collect(liveWorkspace.sessions);
    const sync = (session: TreeSession): TreeSession => {
      const live = sessions.get(session.path);
      return {
        ...session,
        runtimeId: live ? live.runtimeId : session.runtimeId,
        copies: session.copies?.map(sync),
      };
    };
    return { ...workspace, open: liveWorkspace.open, sessions: workspace.sessions.map(sync) };
  });
}

function WorkspacesView({ hub, tree, runtimes, active, folded, reload, onFold, onOpen, onFocus, onClose, liveIds, attentionIds, runningIds, unreadIds, sentIds, onRename, onError, adder }: Props) {
  const [busy, setBusy] = useState("");
  const [confirm, setConfirm] = useState("");
  // Renaming is a pencil, not a double-click: a single click already opens the
  // session, so a double one would open it twice on the way to the edit.
  const [editing, setEditing] = useState("");
  const [sessionLimits, setSessionLimits] = useState<Record<string, number>>({});
  const [tip, setTip] = useState<SessionTip | null>(null);
  const sessionDetails = useRef(new Map<string, string>());
  // Conversations whose conflict copies the reader asked to see.
  const [spread, setSpread] = useState<Set<string>>(new Set());
  const [searchOpen, setSearchOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [caseSensitive, setCaseSensitive] = useState(false);
  const [searchContent, setSearchContent] = useState(false);
  const [searchTree, setSearchTree] = useState<TreeWorkspace[]>([]);
  const [searchBusy, setSearchBusy] = useState(false);
  const [searchProgress, setSearchProgress] = useState<SessionSearchProgress | null>(null);
  const searchSequence = useRef(0);
  const searchCache = useRef(new Map<string, { tree: TreeWorkspace[]; progress: SessionSearchProgress }>());
  // The kernel refuses past its own ceiling either way; this only decides when
  // the button greys out instead of failing on click.
  const maxPanes = hub.maxPanes();
  const full = runtimes.length >= maxPanes;
  // Two folders can share a name — a worktree copy carries the project's own.
  // Only then is the extra word worth the room it takes.
  const normalizedQuery = query.trim();
  const searching = normalizedQuery.length > 0;
  const shownTree = searching ? searchTree : tree;
  const fallbackTree = hub.searchSessions ? null : tree;
  const twice = new Set(shownTree.map((w) => w.name).filter((n, i, all) => all.indexOf(n) !== i));

  useEffect(() => {
    searchCache.current.clear();
    setSearchTree((current) => current.length > 0 ? syncSearchTreeState(current, tree) : current);
  }, [tree]);

  useEffect(() => {
    const sequence = ++searchSequence.current;
    if (!normalizedQuery) {
      setSearchTree([]);
      setSearchBusy(false);
      setSearchProgress(null);
      return;
    }
    const abort = new AbortController();
    const cacheKey = `${caseSensitive ? "1" : "0"}\u0000${searchContent ? "1" : "0"}\u0000${normalizedQuery}`;
    const cached = searchCache.current.get(cacheKey);
    if (cached) {
      setSearchTree(cached.tree);
      setSearchProgress(cached.progress);
      setSearchBusy(false);
      return;
    }
    setSearchBusy(true);
    setSearchTree([]);
    setSearchProgress({ phase: "indexing", scanned: 0, total: 0, matches: 0 });
    let latestProgress: SessionSearchProgress = { phase: "indexing", scanned: 0, total: 0, matches: 0 };
    const timer = window.setTimeout(() => {
      const request = hub.searchSessions
        ? hub.searchSessions(
            { query: normalizedQuery, caseSensitive, content: searchContent },
            (progress) => {
              latestProgress = progress;
              if (searchSequence.current === sequence) setSearchProgress(progress);
            },
            abort.signal,
          )
        : Promise.resolve((fallbackTree ?? []).map((workspace) => ({
            ...workspace,
            sessions: workspace.sessions.filter((session) => {
              const title = session.title || session.name;
              return caseSensitive
                ? title.includes(normalizedQuery)
                : title.toLocaleLowerCase().includes(normalizedQuery.toLocaleLowerCase());
            }),
          })).filter((workspace) => workspace.sessions.length > 0));
      void request.then((next) => {
        if (searchSequence.current === sequence) {
          setSearchTree(next);
          if (!hub.searchSessions) {
            const total = (fallbackTree ?? []).reduce((sum, workspace) => sum + workspace.sessions.length, 0);
            const matches = next.reduce((sum, workspace) => sum + workspace.sessions.length, 0);
            latestProgress = { phase: "done", scanned: total, total, matches };
            setSearchProgress(latestProgress);
          }
          const matches = next.reduce((sum, workspace) => sum + workspace.sessions.length, 0);
          const progress = { ...latestProgress, phase: "done" as const, matches };
          searchCache.current.set(cacheKey, { tree: next, progress });
          if (searchCache.current.size > 32) searchCache.current.delete(searchCache.current.keys().next().value!);
        }
      }).catch((error) => {
        if (searchSequence.current === sequence && !(error instanceof DOMException && error.name === "AbortError")) onError(error);
      }).finally(() => {
        if (searchSequence.current === sequence) setSearchBusy(false);
      });
    }, 180);
    return () => {
      window.clearTimeout(timer);
      abort.abort();
    };
  }, [caseSensitive, fallbackTree, hub, normalizedQuery, onError, searchContent]);

  // A row that is already open is a pane to focus, never a second runtime for
  // one transcript — the kernel refuses that, and it is what forked a recovery
  // branch on every save when two writers shared a file.
  const pick = async (ws: TreeWorkspace, session: TreeSession) => {
    if (session.runtimeId) {
      onFocus(session.runtimeId);
      return;
    }
    setBusy(session.path);
    try {
      await onOpen({ root: ws.root, sessionPath: session.path });
    } catch (e) {
      onError(e);
    } finally {
      setBusy("");
    }
  };

  const startSession = async (ws: TreeWorkspace) => {
    setBusy("new:" + ws.root);
    try {
      await onOpen({ root: ws.root });
    } catch (e) {
      onError(e);
    } finally {
      setBusy("");
    }
  };

  const panesOf = (root: string) => runtimes.filter((rt) => rt.root === root).map((rt) => rt.id);

  const showSessionTip = (row: HTMLElement, session: TreeSession) => {
    const label = row.querySelector<HTMLElement>(".sesstitle");
    const runner = row.querySelector<HTMLElement>(".sesstitle-runner");
    if (label && runner && runner.scrollWidth > label.clientWidth) {
      label.dataset.marquee = "";
      const travel = label.clientWidth - runner.scrollWidth;
      label.style.setProperty("--sess-travel", `${travel}px`);
      // Move at 180% of the old nominal reading speed, without a hover delay.
      // Long titles still get proportionally more time than short ones.
      label.style.setProperty("--sess-duration", `${Math.max(4, Math.abs(travel) / 28.8)}s`);
    } else if (label) {
      delete label.dataset.marquee;
    }
    const rect = row.getBoundingClientRect();
    const zoom = Number.parseFloat(getComputedStyle(document.documentElement).zoom) || 1;
    const position = sessionTipPosition(rect, { width: window.innerWidth, height: window.innerHeight }, zoom);
    const fallback = session.title || session.name;
    setTip({
      key: session.path,
      title: sessionDetails.current.get(session.path) || fallback,
      time: sessionTime(session.updatedAt),
      ...position,
    });
    if (!sessionDetails.current.has(session.path)) {
      void hub.sessionDetail(session.path).then((detail) => {
        const full = detail.trim();
        if (!full) return;
        sessionDetails.current.set(session.path, full);
        setTip((current) => (current?.key === session.path ? { ...current, title: full } : current));
      }).catch(() => {});
    }
  };

  const dropWorkspace = async (ws: TreeWorkspace) => {
    if (confirm !== ws.root) {
      setConfirm(ws.root);
      return;
    }
    setConfirm("");
    try {
      // Closed here for the same reason dropSession does it: the kernel will not
      // pull a folder out from under a pane that is writing, and leaving that to
      // the reader only means asking which of eight tabs belong to this one.
      const open = panesOf(ws.root);
      if (open.length) await onClose(open);
      await hub.removeWorkspace(ws.root);
      await reload();
    } catch (e) {
      onError(e);
    }
  };

  const dropSession = async (session: TreeSession) => {
    if (confirm !== session.path) {
      setConfirm(session.path);
      return;
    }
    setConfirm("");
    try {
      // Waited on, not just fired: the pane's runtime holds the transcript's
      // lease until it is down, and the kernel will not erase a held one.
      if (session.runtimeId) await onClose([session.runtimeId]);
      await hub.removeSession(session.path);
      await reload();
    } catch (e) {
      onError(e);
    }
  };

  const dropDraft = async (runtimeID: string) => {
    setConfirm("");
    try {
      // No transcript exists yet, so deleting an unsent new session only closes
      // its runtime. There is deliberately no filesystem delete behind it.
      await onClose([runtimeID]);
    } catch (e) {
      onError(e);
    }
  };

  return (
    <>
      <div className="rail-hd">
        <div className="lbl">
          {t("工作区")}<span className="c">{searching ? shownTree.length : tree.length}</span>
        </div>
        <button
          className="searchws"
          data-on={searchOpen ? "" : undefined}
          title={t("搜索对话记录")}
          aria-label={t("搜索对话记录")}
          onClick={() => {
            setSearchOpen((open) => {
              if (open) setQuery("");
              return !open;
            });
          }}
        >
          <svg viewBox="0 0 16 16" aria-hidden="true">
            <circle cx="6.8" cy="6.8" r="3.8" />
            <path d="m9.7 9.7 3.1 3.1" />
          </svg>
        </button>
        <button
          className="addws"
          data-busy={adder.busy ? "" : undefined}
          title={t("打开或新建项目…")}
          aria-label={t("打开或新建项目…")}
          onClick={() => adder.add("rail")}
        >
          <svg viewBox="0 0 16 16" aria-hidden="true">
            <path d="M8 3.7v8.6M3.7 8h8.6" />
          </svg>
        </button>
      </div>

      {searchOpen && (
        <div className="wssearch">
          <div className="wssearch-box" data-busy={searchBusy ? "" : undefined}>
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <circle cx="6.8" cy="6.8" r="3.8" />
              <path d="m9.7 9.7 3.1 3.1" />
            </svg>
            <input
              autoFocus
              value={query}
              maxLength={256}
              placeholder={t("搜索对话记录")}
              aria-label={t("搜索对话记录")}
              onChange={(event) => setQuery(event.currentTarget.value)}
              onKeyDown={(event) => {
                if (event.key === "Escape") {
                  setQuery("");
                  setSearchOpen(false);
                }
              }}
            />
            {query && <button aria-label={t("清除搜索")} onClick={() => setQuery("")}>×</button>}
          </div>
          <div className="wssearch-options">
            <label><input type="checkbox" checked={caseSensitive} onChange={(event) => setCaseSensitive(event.currentTarget.checked)} />{t("区分大小写")}</label>
            <label><input type="checkbox" checked={searchContent} onChange={(event) => setSearchContent(event.currentTarget.checked)} />{t("搜索内容")}</label>
          </div>
          {searching && (
            <div className="wssearch-progress" data-phase={(searchProgress ?? { phase: "indexing" }).phase} role="status" aria-live="polite">
              <span>{(searchProgress ?? { phase: "indexing" }).phase === "indexing"
                ? t("正在整理会话…")
                : searchProgress?.phase === "done"
                  ? t("已搜索 {total} 个会话 · 匹配 {matches}", { total: searchProgress.total, matches: searchProgress.matches })
                  : t("已扫描 {scanned} / {total} · 匹配 {matches}", {
                      scanned: searchProgress?.scanned ?? 0,
                      total: searchProgress?.total ?? 0,
                      matches: searchProgress?.matches ?? 0,
                    })}</span>
              <i><b style={!searchProgress || searchProgress.phase === "indexing" ? undefined : { width: `${searchProgress.total > 0 ? Math.round((searchProgress.scanned / searchProgress.total) * 100) : 0}%` }} /></i>
            </div>
          )}
        </div>
      )}

      {adder.typing === "rail" && (
        <form
          className="addpath"
          onSubmit={(ev) => {
            ev.preventDefault();
            const input = ev.currentTarget.elements.namedItem("path") as HTMLInputElement | null;
            adder.setTyping("");
            adder.addPath(input?.value ?? "");
          }}
        >
          <input name="path" autoFocus placeholder={t("文件夹的完整路径")} onBlur={() => adder.setTyping("")} />
        </form>
      )}

      <div className="scroll">
        <div role="tree" aria-label={t("工作区与会话")}>
          {shownTree.map((ws) => {
            const shut = searching ? false : folded.has(ws.root);
            const openPanes = panesOf(ws.root);
            const draftRuntimes = searching ? [] : draftRuntimesForWorkspace(ws.root, runtimes, ws.sessions);
            const workspaceOpen = ws.open || openPanes.length > 0;
            const workspaceAttention = openPanes.some((id) => attentionIds.has(id));
            const workspaceRunning = openPanes.some((id) => runningIds.has(id));
            const workspaceUnread = openPanes.some((id) => unreadIds.has(id));
            const sessionLimit = searching ? ws.sessions.length : (sessionLimits[ws.root] ?? INITIAL_SESSIONS);
            const moreLabel = sessionMoreLabel(sessionLimit, ws.sessions.length);
            // Only while the question is on screen: panesOf walks every runtime.
            const doomed = confirm === ws.root ? openPanes : [];
            const busyPanes = liveIds(doomed).length;
            return (
              <div className="wsnode" key={ws.root} data-missing={ws.missing ? "" : undefined}>
                {confirm === ws.root ? (
                  <Confirm
                    what={`从列表移除「${ws.name}」？`}
                    hint={removeHint(doomed.length, busyPanes)}
                    go={t("移除")}
                    danger={busyPanes > 0}
                    onGo={() => void dropWorkspace(ws)}
                    onCancel={() => setConfirm("")}
                  />
                ) : (
                  <div
                    className="wsrow"
                    role="treeitem"
                    tabIndex={0}
                    aria-expanded={!shut}
                    data-open={workspaceOpen ? "" : undefined}
                    data-attention={workspaceAttention ? "" : undefined}
                    data-running={workspaceRunning ? "" : undefined}
                    data-unread={workspaceUnread ? "" : undefined}
                    onClick={() => onFold(ws.root, !shut)}
                    onKeyDown={(ev) => {
                      if (ev.key === "Enter" || ev.key === " ") {
                        ev.preventDefault();
                        onFold(ws.root, !shut);
                      }
                    }}
                  >
                    <button
                      className="twist"
                      onClick={(ev) => {
                        ev.stopPropagation();
                        onFold(ws.root, !shut);
                      }}
                      aria-label={t(shut ? "展开" : "收起")}
                    >
                      <svg viewBox="0 0 16 16" aria-hidden="true">
                        <path className="folder-back" d="M1.8 4.4h4.4l1.2 1.4h6.8v6.8H1.8z" />
                        {!shut && <path className="folder-front" d="M1.8 6.3h12.5l-1.4 6.3H2.8z" />}
                      </svg>
                    </button>
                    <span className="wsname" title={ws.root}>
                      {ws.name}
                    </span>
                    {(ws.isolated || twice.has(ws.name)) && (
                      <span className="wstag">{ws.isolated ? t("隔离") : parentOf(ws.root)}</span>
                    )}
                    {workspaceOpen && <i className="pip wspip" aria-label={t("有已打开的会话")} />}
                    <span className="wscount">{ws.sessions.length + draftRuntimes.length}</span>
                    <span className="wsactions">
                      <button
                        className="wsnew"
                        data-busy={busy === "new:" + ws.root ? "" : undefined}
                        disabled={full || ws.missing}
                        title={full ? t("最多同时开 {n} 个面板，先关掉一个", { n: maxPanes }) : t("在 {name} 下开一个新会话", { name: ws.name })}
                        aria-label={t("新建会话")}
                        onClick={(ev) => {
                          ev.stopPropagation();
                          void startSession(ws);
                        }}
                      >
                        <svg viewBox="0 0 16 16" aria-hidden="true">
                          <path d="M3 2.5h6.5M3 2.5v11h10v-6" />
                          <path d="m8.1 9.3.3-2 4.8-4.8 1.8 1.8-4.8 4.8z" />
                        </svg>
                      </button>
                      <button
                        className="wsdel"
                        title={t("从列表移除（不删除任何文件）")}
                        aria-label={t("从列表移除")}
                        onClick={(ev) => {
                          ev.stopPropagation();
                          setConfirm(ws.root);
                        }}
                      >
                        <DeleteGlyph />
                      </button>
                    </span>
                  </div>
                )}

                {!shut &&
                  draftRuntimes.map((rt) => {
                    const on = rt.id === active;
                    const draftKey = `draft:${rt.id}`;
                    if (confirm === draftKey) {
                      return (
                        <Confirm
                          key={draftKey}
                          what={t("删除这个尚未发送的新会话？")}
                          hint={t("没有会话记录文件，只会关闭这个标签")}
                          go={t("删除")}
                          danger
                          onGo={() => void dropDraft(rt.id)}
                          onCancel={() => setConfirm("")}
                        />
                      );
                    }
                    return (
                      <div
                        key={draftKey}
                        className="sessrow"
                        role="treeitem"
                        aria-selected={on}
                        data-on={on ? "" : undefined}
                        data-live=""
                        data-running={runningIds.has(rt.id) ? "" : undefined}
                        data-unread={unreadIds.has(rt.id) ? "" : undefined}
                        data-sent={sentIds.has(rt.id) ? "" : undefined}
                        onClick={() => onFocus(rt.id)}
                        title={t("新会话")}
                      >
                        <i className="pip" />
                        <span className="sesstitle">
                          <span className="sesstitle-runner">{t("新会话")}</span>
                        </span>
                        <span className="sessmeta">{t("空会话")}</span>
                        <span className="sessactions">
                          <button
                            className="wsdel"
                            title={t("删除这个会话")}
                            aria-label={t("删除这个会话")}
                            onClick={(ev) => {
                              ev.stopPropagation();
                              setConfirm(draftKey);
                            }}
                          >
                            <DeleteGlyph />
                          </button>
                        </span>
                      </div>
                    );
                  })}

                {!shut &&
                  ws.sessions.slice(0, sessionLimit).map((session) => {
                    const on = session.runtimeId === active;
                    if (confirm === session.path) {
                      return (
                        <Confirm
                          key={session.path}
                          what={`删除「${session.title || session.name}」？`}
                          hint={t(session.runtimeId ? "它的面板会先关掉" : "连同它的记录一起删掉")}
                          go="删除"
                          danger
                          onGo={() => void dropSession(session)}
                          onCancel={() => setConfirm("")}
                        />
                      );
                    }
                    const copies = session.copies ?? [];
                    const open = spread.has(session.path);
                    return (
                      <Fragment key={session.path}>
                      <div
                        className="sessrow"
                        role="treeitem"
                        aria-selected={on}
                        data-on={on ? "" : undefined}
                        data-live={session.runtimeId ? "" : undefined}
                        data-running={session.runtimeId && runningIds.has(session.runtimeId) ? "" : undefined}
                        data-unread={session.runtimeId && unreadIds.has(session.runtimeId) ? "" : undefined}
                        data-sent={session.runtimeId && sentIds.has(session.runtimeId) ? "" : undefined}
                        data-busy={busy === session.path ? "" : undefined}
                        onClick={() => void pick(ws, session)}
                        onMouseEnter={(ev) => showSessionTip(ev.currentTarget, session)}
                        onMouseLeave={() => setTip((current) => (current?.key === session.path ? null : current))}
                      >
                        <i className="pip" />
                        {editing === session.path ? (
                          <input
                            className="sessedit"
                            aria-label={t("重命名这个会话")}
                            autoFocus
                            defaultValue={session.title || session.name}
                            onClick={(ev) => ev.stopPropagation()}
                            onBlur={(ev) => {
                              setEditing("");
                              const next = ev.currentTarget.value.trim();
                              if (next && next !== (session.title || session.name)) onRename(session.path, next);
                            }}
                            onKeyDown={(ev) => {
                              if (ev.key === "Enter") ev.currentTarget.blur();
                              if (ev.key === "Escape") {
                                // Abandoning a rename is not stopping the run behind it.
                                ev.stopPropagation();
                                ev.currentTarget.value = session.title || session.name;
                                ev.currentTarget.blur();
                              }
                            }}
                          />
                        ) : (
                          <span className="sesstitle">
                            <span className="sesstitle-runner">{session.title || session.name}</span>
                          </span>
                        )}
                        <span className="sessmeta">{session.turns ? t("{n} 轮", { n: session.turns }) : t("空会话")}</span>
                        {copies.length > 0 && (
                          <button
                            className="sesscopies"
                            aria-expanded={open}
                            title={t("这次对话被外部程序改写时留下的副本")}
                            onClick={(ev) => {
                              ev.stopPropagation();
                              setSpread((prev) => {
                                const next = new Set(prev);
                                if (open) next.delete(session.path);
                                else next.add(session.path);
                                return next;
                              });
                            }}
                          >
                            {`+${copies.length}`}
                          </button>
                        )}
                        <span className="sessactions">
                          <button
                            className="sessedit-btn"
                            title={t("重命名")}
                            aria-label={t("重命名这个会话")}
                            onClick={(ev) => {
                              ev.stopPropagation();
                              setEditing(session.path);
                            }}
                          >
                            <svg viewBox="0 0 16 16" aria-hidden="true">
                              <path d="m3 11.8.6-2.7 6.2-6.2 2.3 2.3-6.2 6.2z" />
                              <path d="m8.8 3.9 2.3 2.3M3 13h10" />
                            </svg>
                          </button>
                          <button
                            className="wsdel"
                            title={t("删除这个会话")}
                            aria-label={t("删除这个会话")}
                            onClick={(ev) => {
                              ev.stopPropagation();
                              setConfirm(session.path);
                            }}
                          >
                            <DeleteGlyph />
                          </button>
                        </span>
                      </div>
                      {open &&
                        copies.map((copy) =>
                          confirm === copy.path ? (
                            <Confirm
                              key={copy.path}
                              what={t("删除这份恢复副本？")}
                              hint={t("连同它的记录一起删掉")}
                              go={t("删除")}
                              danger
                              onGo={() => void dropSession(copy)}
                              onCancel={() => setConfirm("")}
                            />
                          ) : (
                            <div
                              key={copy.path}
                              className="sessrow sesscopy"
                              role="treeitem"
                              data-busy={busy === copy.path ? "" : undefined}
                              onClick={() => void pick(ws, copy)}
                            >
                              <i className="pip" />
                              <span className="sesstitle"><span className="sesstitle-runner">{t("恢复副本")}</span></span>
                              <span className="sessmeta">{copy.turns ? t("{n} 轮", { n: copy.turns }) : t("空会话")}</span>
                              <span className="sessactions">
                                <button
                                  className="wsdel"
                                  title={t("删除这个会话")}
                                  aria-label={t("删除这个会话")}
                                  onClick={(ev) => {
                                    ev.stopPropagation();
                                    setConfirm(copy.path);
                                  }}
                                >
                                  <DeleteGlyph />
                                </button>
                              </span>
                            </div>
                          ),
                        )}
                      </Fragment>
                    );
                  })}

                {!searching && !shut && ws.sessions.length > INITIAL_SESSIONS && (
                  <button
                    className="sessmore"
                    onClick={() =>
                      setSessionLimits((prev) => ({
                        ...prev,
                        [ws.root]: nextSessionLimit(sessionLimit, ws.sessions.length),
                      }))
                    }
                  >
                    {moreLabel}
                  </button>
                )}
              </div>
            );
          })}
          {!searching && tree.length === 0 && <div className="ws-empty">{t("还没有文件夹")}</div>}
          {searching && !searchBusy && shownTree.length === 0 && <div className="ws-empty">{t("没有匹配的会话")}</div>}
        </div>
      </div>

      {tip && (
        <div className="sesstip" role="tooltip" style={{ top: tip.top, left: tip.left }}>
          <strong>{tip.title}</strong>
          <time>{tip.time}</time>
        </div>
      )}

    </>
  );
}

// Panes report upward on every usage round, so the window repaints often; the
// tree it holds does not change nearly that often.
export const Workspaces = memo(WorkspacesView);

// Removing a folder closes its panes, and closing one stops what it is running.
// That price is said here rather than discovered afterwards — the kernel refuses
// the removal either way, and a refusal names no pane the reader can go find.
export function removeHint(panes: number, live: number): string {
  if (panes === 0) return t("不会删除任何文件");
  if (live === 0) return t("会先关掉 {n} 个面板；不会删除任何文件", { n: panes });
  return t("会先关掉 {n} 个面板，其中 {live} 个还在跑；不会删除任何文件", { n: panes, live });
}

// 确认不跟原来那行抢位置：把「×」换成「移除」两个字，宽度一变就把文件夹名挤扁
// 了。整行换成一条问句，取消永远在手边，误点的代价是零。
function Confirm({
  what,
  hint,
  go,
  danger,
  onGo,
  onCancel,
}: {
  what: string;
  hint?: string;
  go: string;
  danger?: boolean;
  onGo: () => void;
  onCancel: () => void;
}) {
  return (
    <div className="wsconfirm" role="alertdialog" aria-label={what}>
      <div className="wsconfirm-t">
        <span className="q">{what}</span>
        {hint && <span className="h">{hint}</span>}
      </div>
      <div className="wsconfirm-a">
        <button onClick={onCancel}>{t("取消")}</button>
        <button autoFocus data-danger={danger ? "" : undefined} onClick={onGo}>
          {go}
        </button>
      </div>
    </div>
  );
}
