import { useEffect, useRef, useState } from "react";
import { t } from "../../i18n";
import { nestLabel } from "../delegation";
import type { ExtensionSurface, Tool } from "../../port/wire";
import type { RewindPlan, RewindResult } from "../../port/port";
import { categoryOf, labelFor, mcpOrigin, runLabelFor } from "../icons";
import { Sym, glyphFor } from "../Sym";
import { GOAL_STATUS, argOf, argValue, goalUpdate, shortArgs } from "../args";
import { Cost } from "../Cost";
import { seconds, tokens } from "../../i18n/format";
import { parsePlan } from "../../state/session";
import { DiffView } from "./DiffView";
import { entranceFirst } from "./entrance";
import { Clip, ToolOutput } from "./ToolOutput";
import { ExtensionView } from "./ExtensionView";
import { ShowImageThumbnail, ViewImageLink } from "../ImagePreview";

// The spec pops a symbol as it settles — colour arriving is the finish signal.
// Only the transition may fire it: a restored transcript is all settled cards,
// and marking them done would pop the whole page on load.
// The head crossfades before it swaps: "「正在读取…」→「读了 7 个文件」是这一步
// 唯一的状态跃迁，别用 0ms 换掉它". 90ms out, then the settled text.
const SWAP = 90;

// wait durations in the card's own words: "45s" under a minute, "1m 15s"
// above - the same bound the prompt's wait policy names.
const duration = (ms: number) => {
  const s = Math.max(0, Math.round(ms / 1000));
  return s >= 60 ? `${Math.floor(s / 60)}m ${s % 60}s` : `${s}s`;
};

// Owned by the desktop wait-hint switch. While a wait call runs it counts up
// and down the bound (the model's timeout_seconds, or the default 2 minutes)
// once settled it keeps the total. Off, the card shows nothing extra.
function WaitHint({ tool, running }: { tool: Tool; running: boolean }) {
  const [now, setNow] = useState(() => Date.now());
  const last = useRef(now);
  useEffect(() => {
    if (!running) return;
    const id = setInterval(() => {
      last.current = Date.now();
      setNow(last.current);
    }, 1000);
    return () => clearInterval(id);
  }, [running]);
  if (running) {
    const budget = (() => {
      if (!tool.args) return 120_000;
      try {
        const v = JSON.parse(tool.args) as { timeout_seconds?: unknown };
        return typeof v.timeout_seconds === "number" && v.timeout_seconds > 0 ? v.timeout_seconds * 1000 : 120_000;
      } catch {
        return 120_000;
      }
    })();
    const elapsed = tool.startedAt ? now - tool.startedAt : 0;
    const left = Math.max(0, budget - elapsed);
    return (
      <span className="tag" title={t("wait 正在等待，超时上限取自参数或默认 2 分钟")}>
        {t("已等待 {elapsed} · 预计剩余 {left}", { elapsed: duration(elapsed), left: duration(left) })}
      </span>
    );
  }
  return tool.startedAt ? (
    <span className="tag" title={t("wait 总耗时")}>{t("共 {duration}", { duration: duration(last.current - tool.startedAt) })}</span>
  ) : null;
}

function useSettling(running: boolean): { pop: boolean; swap: boolean } {
  const [pop, setPop] = useState(false);
  const [swap, setSwap] = useState(false);
  const was = useRef(running);
  useEffect(() => {
    const fell = was.current && !running;
    was.current = running;
    if (!fell) return;
    setPop(true);
    setSwap(true);
    const a = setTimeout(() => setSwap(false), SWAP);
    const b = setTimeout(() => setPop(false), 340);
    return () => {
      clearTimeout(a);
      clearTimeout(b);
    };
  }, [running]);
  return { pop, swap };
}

// The headline argument stays one line (96-character summary plus ellipsis), but
// the shortArgs cut happens in the data layer — the DOM never held the tail —
// so a truncated long path expands by re-reading the raw JSON, not by
// un-truncating the summary. Click the argument to toggle full value. A cut
// value ends in "……" so it reads as expandable without hovering or clicking:
// the CSS ellipsis alone never fires on a wide card where 96 characters fit.
export function selectionIsActive(selection: Pick<Selection, "isCollapsed"> | null): boolean {
  return selection?.isCollapsed === false;
}

export function pointerGestureSelectedText(
  start: { x: number; y: number } | null,
  end: { x: number; y: number },
  selection: Pick<Selection, "isCollapsed"> | null,
): boolean {
  if (selectionIsActive(selection)) return true;
  if (!start) return false;
  return Math.hypot(end.x - start.x, end.y - start.y) > 4;
}

function CardArg({ raw, toolName = "", streaming, chars }: { raw?: string; toolName?: string; streaming?: boolean; chars?: number }) {
  const [open, setOpen] = useState(false);
  const pointerStart = useRef<{ x: number; y: number } | null>(null);
  if (streaming) {
    return (chars ?? 0) > 0 ? <span className="arg shim">{tokens(chars!)} 字符</span> : null;
  }
  if (!raw) return null;
  const brief = shortArgs(raw, toolName);
  if (!brief) return null;
  const full = argValue(raw, toolName);
  const expandable = full.length > brief.length;
  return (
    <span
      className={open ? "arg open" : "arg"}
      data-search-body
      title={expandable ? t(open ? "收起" : "展开完整参数") : undefined}
      role={expandable ? "button" : undefined}
      onPointerDown={expandable ? (event) => {
        pointerStart.current = { x: event.clientX, y: event.clientY };
      } : undefined}
      onPointerCancel={expandable ? () => { pointerStart.current = null; } : undefined}
      onClick={expandable ? (event) => {
        const start = pointerStart.current;
        pointerStart.current = null;
        if (pointerGestureSelectedText(start, { x: event.clientX, y: event.clientY }, window.getSelection())) return;
        setOpen((value) => !value);
      } : undefined}
    >
      {open ? full : expandable ? brief + "……" : brief}
    </span>
  );
}

export function ToolCard({
  itemId, tool, running, children = [], takeover, onExtInvoke, onPrepareFileRevert, onCommitFileRevert, waitHintEnabled = false, searchHit = false,
}: {
  itemId?: string;
  tool: Tool;
  running: boolean;
  // 会话内查找命中落在这张卡上：输出自动展开，让命中词看得见。
  searchHit?: boolean;
  // The desktop "optimize built-in prompt" switch gates the wait card's live
  // timing; off keeps the pre-switch surface exactly as it was.
  waitHintEnabled?: boolean;
  children?: Tool[];
  // Reverting the file this call wrote. Optional: a card drawn outside a live
  // pane (history, a fixture) has nothing to revert against.
  onPrepareFileRevert?: (path: string) => Promise<RewindPlan>;
  onCommitFileRevert?: (planId: string, resolution?: string) => Promise<RewindResult>;
  // A view an extension published against this call. It replaces the body only.
  takeover?: ExtensionSurface;
  onExtInvoke?: (actionId: string) => void;
}) {
  // 入场动画一生只播一次：虚拟化重挂载时不再重播（否则深色主题下黑一下）。
  const [entrance] = useState(() => entranceFirst(itemId));
  // use_capability is the proxy most tools are reached through — the provider
  // sees thirteen names and everything else routes via it — so it says nothing
  // about who answered. Name the resolved tool; only a target that really is an
  // MCP tool reads MCP, which labelFor decides from the mcp__ prefix.
  const shown = tool.resolvedName || tool.name;
  // Running and settled are two different lines: the category says what it is
  // doing now, the label says what it was once it is done.
  const head = running ? runLabelFor(shown) : labelFor(shown);
  // A write's payload streams as arguments, and the provider only reports how
  // many characters have landed — the JSON is unparseable until the last one.
  // Showing that count is the difference between a card that is visibly filling
  // and one that sits blank until the whole file arrives at once.
  const streaming = running && !tool.args && (tool.argChars ?? 0) > 0;
  const arg = tool.name === "todo_write" ? null : <CardArg raw={tool.args} toolName={shown} streaming={streaming} chars={tool.argChars ?? 0} />;
  // A shell result carries its exit status separately from stdout, and stdout
  // alone cannot say whether the command worked.
  const ex = tool.execution;
  const bad = ex && ((ex.state && ex.state !== "completed") || (ex.exitCode ?? 0) !== 0);
  // The number is the actionable half; the state only says that something went
  // wrong, which the colour already says.
  const badLabel = !ex ? "" : (ex.exitCode ?? 0) !== 0 ? `exit ${ex.exitCode}` : (ex.state ?? "");
  // Which server answered belongs on the card, not in a panel: this is the
  // moment the user can judge whether an external service should have run.
  const from = mcpOrigin(shown);
  // A delegated step is only auditable if it names the profile that ran: "a
  // subagent" is not a thing you can go read, "skill:security-review" is.
  const who = tool.profile?.name?.trim();
  const settling = useSettling(running);
  // A refused call carries the same sentence twice: the kernel writes it to the
  // model as output and to the reader as an error. Rendering both prints it
  // twice, and the second copy reads like a second failure.
  const echoed = !!tool.err && tool.err.trim() === (tool.output ?? "").trim();
  // update_goal's payload is the model's own prose about the turn. Its shape is
  // one claim — done, still going, or stuck — so the card says the claim rather
  // than the object carrying it.
  const goal = tool.name === "update_goal" ? goalUpdate(tool.args) : null;
	const browserScreenshot = shown === "browser_read" && argOf(tool.args, "what") === "screenshot";
	const sourceImagePath = shown === "view_image" || shown === "show_image" ? argOf(tool.args, "path", "file_path") : "";
	const imagePath = browserScreenshot ? (tool.imagePath || "") : sourceImagePath ? (tool.imagePath || sourceImagePath) : "";
  return (
    <div className="call" data-entrance={entrance ? undefined : "off"} data-item={itemId} data-k={KINDED.has(categoryOf(shown)) ? categoryOf(shown) : undefined} data-running={running ? "" : undefined}>
      <div className="g">
        <Sym glyph={glyphFor(shown)} done={settling.pop} />
        <span className="line" />
      </div>
      <div className="c">
        <div className="hl" data-swap={settling.swap ? "" : undefined}>
          <span className={running ? "nm shim" : "nm"}>{head}</span>
          {who && <span className="who" title={t("按 {name} 这份技能的设定跑的子代理", { name: who })}>{who}</span>}
          {from && <span className="src" title={t("外部服务 {name} 提供的工具", { name: from.server })}>{from.server}</span>}
          <span className="tag" title={tagHint(tool)}>{tagFor(tool)}</span>
          {arg}
          {bad && <span className="fail">{badLabel}</span>}
          {tool.name === "wait" && waitHintEnabled ? <WaitHint tool={tool} running={running} /> : null}
          <Cost tools={[tool]} />
        </div>
        <div className="out">
          {/* A takeover replaces what the body shows, never the frame around
              it: the tool's name, its status and the attribution below stay
              the host's, so a redrawn card is still recognisably this call and
              still visibly the extension's work. */}
          {takeover ? (
            <>
              <ExtensionView body={takeover.view?.body ?? []} onAction={(id) => onExtInvoke?.(id)} />
              <div className="drawnby">{t("由 {name} 渲染", { name: takeover.pluginId })}</div>
            </>
          ) : (
            <>
          {tool.diff && (
            <div data-search-body>
              <DiffView
                diff={tool.diff}
                path={argOf(tool.args, "path", "file_path")}
                onPrepare={onPrepareFileRevert}
                onCommit={onCommitFileRevert}
              />
            </div>
          )}
          {!tool.diff && tool.name === "todo_write" && <Steps tool={tool} />}
          {goal && (
            <div className="goalup" data-s={GOAL_STATUS[goal.status]?.[1] ?? "run"}>
              <span className="st">{t(GOAL_STATUS[goal.status]?.[0] ?? goal.status)}</span>
              {goal.reason && <span className="rs" data-search-body>{goal.reason}</span>}
            </div>
          )}
		  {imagePath && children.length === 0 && (browserScreenshot
		    ? <>
		        {tool.output && <ToolOutput name={shown} text={tool.output} bound={tool.bound} id={tool.id} forceOpen />}
		        <ShowImageThumbnail path={imagePath} displayPath={t("浏览器截图")} detail={tool.output} occurrenceKey={`tool:${tool.id}`} />
		      </>
		    : shown === "show_image"
		      ? <ShowImageThumbnail path={imagePath} displayPath={sourceImagePath} detail={tool.output} occurrenceKey={`tool:${tool.id}`} />
		      : <ViewImageLink path={imagePath} displayPath={sourceImagePath} detail={tool.output} occurrenceKey={`tool:${tool.id}`} />)}
          {!imagePath && !tool.diff && !goal && tool.name !== "todo_write" && tool.output && !echoed && children.length === 0 && (
            <ToolOutput name={shown} text={tool.output} bound={tool.bound} id={tool.id} forceOpen={searchHit} />
          )}
            </>
          )}
          {/* The error stays outside the takeover: an extension may redraw what
              a call produced, never whether it failed. */}
          {tool.err && (
            <Clip id={tool.id ? `${tool.id}:err` : undefined} deps={tool.err} forceOpen={searchHit}>
              <div className="txt bad">{tool.err}</div>
            </Clip>
          )}
          {children.length > 0 && (
            <div className="nest">
              <div className="nest-hd">
                <i className="pip" />
                <span className="who">{nestLabel(who, tool.profile?.count, children.length)}</span>
                <span className="prof">{t("独立上下文 · 不进主轨迹")}</span>
                {/* 委派出去那部分的账：耗时是父调用的，token 是子步骤各自留下的 */}
                <span className="rt">
                  {[
                    tool.durationMs ? seconds(tool.durationMs) : "",
                    childTokens(children) ? tokens(childTokens(children)) : "",
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
              </div>
              <div className="nest-bd">
                {children.map((c) => (
                  <NestedCall key={c.id} tool={c} forceOpen={searchHit} />
                ))}
              </div>
              {/* What the delegate handed back closes its own panel: outside it,
                  the sentence reads as the main run's conclusion. */}
              {tool.output && <div className="nest-ret" data-search-body>{tool.output}</div>}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function NestedCall({ tool, forceOpen = false }: { tool: Tool; forceOpen?: boolean }) {
  const shown = tool.resolvedName || tool.name;
	const browserScreenshot = shown === "browser_read" && argOf(tool.args, "what") === "screenshot";
	const sourceImagePath = shown === "view_image" || shown === "show_image" ? argOf(tool.args, "path", "file_path") : "";
	const imagePath = browserScreenshot ? (tool.imagePath || "") : sourceImagePath ? (tool.imagePath || sourceImagePath) : "";
  return (
    <div className="call" data-k={KINDED.has(categoryOf(shown)) ? categoryOf(shown) : undefined}>
      <div className="g">
        <Sym glyph={glyphFor(shown)} />
        <span className="line" />
      </div>
      <div className="c">
        <div className="hl">
          <span className="nm">{labelFor(shown)}</span>
          <span className="tag" title={tagHint(tool)}>{tagFor(tool)}</span>
          <CardArg raw={tool.args} toolName={shown} />
          <Cost tools={[tool]} />
        </div>
		{imagePath && <div className="out">{browserScreenshot
		  ? <>
		      {tool.output && <ToolOutput name={shown} text={tool.output} id={tool.id} forceOpen />}
		      <ShowImageThumbnail path={imagePath} displayPath={t("浏览器截图")} detail={tool.output} occurrenceKey={`tool:${tool.id}`} />
		    </>
		  : shown === "show_image"
		    ? <ShowImageThumbnail path={imagePath} displayPath={sourceImagePath} detail={tool.output} occurrenceKey={`tool:${tool.id}`} />
		    : <ViewImageLink path={imagePath} displayPath={sourceImagePath} detail={tool.output} occurrenceKey={`tool:${tool.id}`} />}</div>}
        {!imagePath && tool.output && (
          <div className="out">
            <ToolOutput name={shown} text={tool.output} id={tool.id} forceOpen={forceOpen} />
          </div>
        )}
        {tool.err && (
          <Clip id={tool.id ? `${tool.id}:err` : undefined} deps={tool.err} forceOpen={forceOpen}>
            <div className="txt bad">{tool.err}</div>
          </Clip>
        )}
      </div>
    </div>
  );
}

// The plan is the one payload the flow shows twice on purpose: the rail tracks
// it for the rest of the turn, the card records what it was when it was written.
function Steps({ tool }: { tool: Tool }) {
  const steps = parsePlan(tool);
  if (!steps?.length) return <span className="fold">{t("计划已进右栏")}</span>;
  const now = steps.findIndex((s) => !s.done);
  return (
    <div className="steps">
      {steps.map((st, i) => (
        <div className="s" key={i} data-done={st.done ? "" : undefined} data-now={i === now ? "" : undefined}>
          <span className="b">{st.done ? "✓" : i + 1}</span>
          <span className="t">
            <span className="ln">{st.text}</span>
          </span>
        </div>
      ))}
    </div>
  );
}

const childTokens = (kids: Tool[]) => kids.reduce((n, k) => n + (k.contextTokens ?? 0), 0);


// An identifier reads correctly in the mono tag and nowhere else, so this is the
// one place a raw tool id is allowed to surface. A shell call spends it on the
// interpreter instead: the name above already says "Bash", and on a host without
// one the command was actually handed to PowerShell — which is the difference
// between a command that works and the same text failing on '&&'.
const tagFor = (tool: Tool) => {
  const ex = tool.execution;
  if (ex?.kind === "shell" && ex.shell) return ex.shell;
  return mcpOrigin(tool.resolvedName || tool.name)?.tool ?? (tool.resolvedName || tool.name);
};

const SHELL_HINT: Record<string, string> = {
  bash: "命令交给 bash 执行",
  "git-bash": "命令交给 Git Bash 执行",
  pwsh: "命令交给 PowerShell 7 执行 —— 语法是 PowerShell，不是 bash",
  powershell: "这台机器上没有 bash，命令交给 Windows PowerShell 执行 —— 它不认 && 和 ||",
};

const tagHint = (tool: Tool) => {
  const ex = tool.execution;
  return ex?.kind === "shell" && ex.shell ? SHELL_HINT[ex.shell] : undefined;
};

// Only the categories the spec gives a colour to; the rest stay neutral.
const KINDED = new Set(["net", "deleg", "write", "mcp", "mem"]);
