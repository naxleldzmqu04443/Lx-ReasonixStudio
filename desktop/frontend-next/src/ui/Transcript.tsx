import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { decimals } from "../i18n/format";
import { t } from "../i18n";
import type { Item, Waiting } from "../state/session";
import type { ExtensionSurface } from "../port/wire";
import type { ApprovalVerdict, Checkpoint, RewindPlan, RewindResult, RewindScope } from "../port/port";
import { RMark } from "./RMark";
import { ToolCard } from "./cards/ToolCard";
import { GuardianCard } from "./cards/GuardianCard";
import { ApprovalCard } from "./cards/ApprovalCard";
import { AskCard } from "./cards/AskCard";
import { SayCard } from "./cards/SayCard";
import { CompactionCard } from "./cards/CompactionCard";
import { ReceiptCard } from "./cards/ReceiptCard";
import { ReadsCard } from "./cards/ReadsCard";
import { UserCard } from "./cards/UserCard";
import { NoticeCard } from "./cards/NoticeCard";
import { RememberCard } from "./cards/RememberCard";
import { ExtensionCard } from "./cards/ExtensionCard";
import { Rail, type RailMark } from "./Rail";
import { revealDelta } from "./search_geometry";
import { findDebug } from "./find_debug";

import { saidBy, search } from "../state/find";
import { shouldFollowTranscript, shouldReleaseTranscriptFollow } from "./transcript_follow";

interface Props {
  items: Item[];
  // The whole turn remains live through model text, tools, compaction and
  // approval waits. Tool cards are content too, even when no text is streaming.
  running: boolean;
  // Changes only when the transcript's composition does — see state/session.
  revision: number;
  waiting: Waiting;
  // Desktop wait-hint switch: with it on, wait cards show their live timing.
  waitHintEnabled?: boolean;
  // Desktop timestamp switch: with it on, user cards show the send-time clock.
  timestampsEnabled?: boolean;
  scroll: RefObject<HTMLDivElement | null>;
  hidden: boolean;
  onPinned: (v: boolean) => void;
  // Bumped to ask for the bottom back — see the effect that consumes it.
  jump: number;
  // 会话内查找（Ctrl+F）：App 层的打开脉冲，与本 pane 是否响应。词和开关
  // 留在 Transcript —— 只有这里同时握着 items 与 Rail。
  findPulse: number;
  findActive: boolean;
  onApprove: (itemId: string, id: string, v: ApprovalVerdict) => void;
  onAnswer: (itemId: string, id: string, answers: { questionId: string; selected: string[] }[]) => void;
  onSuggest: (text: string) => void;
  onForget: (itemId: string, name: string) => void;
  onExtInvoke: (name: string) => void;
  // Views published against a tool call, keyed by anchor. A card looks itself
  // up here rather than being handed one, so an arriving takeover repaints the
  // one card it names and nothing else.
  takeovers?: Record<string, ExtensionSurface>;
  onExtSubmit: (pluginId: string, surfaceId: string, values: Record<string, unknown>) => void;
  // The checkpoint each user card can return to, keyed by item id. Absent for a
  // card whose turn could not be matched — see state/checkpoints.
  needsProject: boolean;
  onOpenProject: () => void;
  onKeepHere: () => void;
  checkpoints: Map<string, Checkpoint>;
  onPrepareRewind: (turn: number, scope: RewindScope) => Promise<RewindPlan>;
  onPrepareFileRevert: (path: string) => Promise<RewindPlan>;
  onCommitFileRevert: (planId: string, resolution?: string) => Promise<RewindResult>;
  onCommitRewind: (planId: string) => Promise<RewindResult>;
  onUndoRewind: (transactionId: string) => Promise<void>;
}

// How many settled cards share one mounting unit. Small enough that scrolling
// mounts a block within a frame, large enough that a long session holds a few
// hundred blocks rather than tens of thousands.
const BLOCK = 48;

// 查找的数据索引只描述卡片正文，DOM 也必须只沿同一批正文节点计数。
// 否则折叠思考、标题、按钮或嵌套卡片会插进 DOM 序号，让第 N 条提示、
 // 橙色高亮与实际文字各指向不同位置。
function searchRoots(card: HTMLElement): HTMLElement[] {
  const all = Array.from(card.querySelectorAll<HTMLElement>("[data-search-body]"));
  const roots = all.filter((el) => !el.parentElement?.closest("[data-search-body]"));
  return roots.length > 0 ? roots : [card];
}

function matchingSearchTextNodes(card: HTMLElement, needle: string, includeMarked = false): Text[] {
  const nodes: Text[] = [];
  for (const root of searchRoots(card)) {
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
      acceptNode: (n) => {
        const p = n.parentElement;
        if (!p || (!includeMarked && p.closest("mark[data-find]"))) return NodeFilter.FILTER_REJECT;
        const tag = p.tagName;
        if (tag === "SCRIPT" || tag === "STYLE" || tag === "TEXTAREA") return NodeFilter.FILTER_REJECT;
        return (n.nodeValue ?? "").toLocaleLowerCase().includes(needle)
          ? NodeFilter.FILTER_ACCEPT
          : NodeFilter.FILTER_REJECT;
      },
    });
    while (walker.nextNode()) nodes.push(walker.currentNode as Text);
  }
  return nodes;
}

// A streamed delta rewrites the last card and leaves every earlier one at the
// same identity, so the settled head is cut into blocks that keep their array
// identity across frames — that is what lets each block memo instead of being
// rebuilt on every chunk of text.
//
// Revision and length decide when to re-cut: anything that edits a card in the
// middle — a tool settling, an approval being answered — bumps the revision by
// construction, and a delta that opens a new message changes the cut. Between
// two revisions this is O(1); on a revision it walks the blocks once and hands
// back the ones whose contents did not move, which is a per-turn cost, not a
// per-frame one.
function useBlocks(items: Item[], cut: number, revision: number): Item[][] {
  const held = useRef<{ at: number; cut: number; blocks: Item[][] }>({ at: -1, cut: -1, blocks: [] });
  if (held.current.at === revision && held.current.cut === cut) return held.current.blocks;

  const prev = held.current.blocks;
  const blocks: Item[][] = [];
  for (let at = 0; at < cut; at += BLOCK) {
    const end = Math.min(at + BLOCK, cut);
    const old = prev[blocks.length];
    let same = old !== undefined && old.length === end - at;
    for (let i = 0; same && i < end - at; i++) same = old[i] === items[at + i];
    blocks.push(same ? old : items.slice(at, end));
  }
  held.current = { at: revision, cut, blocks };
  return blocks;
}

// ── 高度估算 ──────────────────────────────────────────────────────────────
// Virtualisation calls a block's placeholder height the measured one (or this
// estimate before anything measured), and the rail's marks start from the same
// numbers — so placeholder and rail move together and never slide relative to
// the content. The estimate aims at the average, not the maximum: estimating
// tall pushes off-screen content further away, estimating short shoves it up,
// and either one reads as a jump in the scroll.
const LINE_H = 23;
const CHARS_PER_LINE = 88;

// Width-aware line count: CJK glyphs are roughly twice as wide as ASCII, so a
// text that is half Chinese wraps about twice as often as the raw character
// count suggests. Under-estimating is what makes a block grow on first mount.
function textLines(s: string): number {
  let w = 0;
  for (const ch of s) w += ch.charCodeAt(0) > 0x7f ? 2 : 1;
  return Math.max(1, Math.ceil(w / CHARS_PER_LINE));
}

function estimateCardHeight(it: Item): number {
  switch (it.t) {
    case "say": {
      const body = (it.reasoning?.length ?? 0) > it.text.length ? (it.reasoning ?? "") : it.text;
      return 46 + textLines(body) * LINE_H + (it.reasoning ? 34 : 0);
    }
    case "user":
      return 52 + textLines(it.text) * LINE_H;
    case "tool": {
      // One head row plus the output/error lines, capped at 8 lines — a long
      // shell result is a tall card either way, and the cap is what keeps the
      // estimate from ballooning on a 400KB receipt.
      const body = Math.max(it.tool.output?.length ?? 0, it.tool.err?.length ?? 0);
      const lines = body > 0 ? Math.min(8, Math.max(1, Math.ceil(body / 72))) : 1;
      return 58 + lines * LINE_H;
    }
    case "reads": return 88;
    case "guardian": return 64;
    case "approval": return 128;
    case "ask": return 108;
    case "compaction": return 52;
    case "remember": return 96;
    case "receipt": return 60;
    case "extension": return 120;
    case "notice": return 48;
  }
}

function estimateBlockHeight(items: Item[]): number {
  let h = 0;
  for (const it of items) h += estimateCardHeight(it);
  return h;
}

export function Transcript({ items, running, revision, waiting, scroll, hidden, onPinned, jump, onApprove, onAnswer, onSuggest, onForget, onExtInvoke, onExtSubmit, takeovers = {}, checkpoints, onPrepareRewind, onCommitRewind, onUndoRewind, onPrepareFileRevert, onCommitFileRevert, needsProject, onOpenProject, onKeepHere, findPulse, findActive, waitHintEnabled, timestampsEnabled }: Props) {
  // A block the selection touches must not leave the DOM. Unmounting the node a
  // selection is anchored to makes the browser remap that selection onto
  // whatever is still mounted — which reads as "I selected up there and the
  // bottom got selected too".
  const [held, setHeld] = useState<Set<number>>(new Set());

  // Stick to the bottom only while the reader is already there; scrolling up
  // must not be yanked back by incoming frames.
  const [pinned, setPinned] = useState(true);
  const end = useRef<HTMLDivElement>(null);
  const flow = useRef<HTMLDivElement>(null);
  // Read from observer callbacks that must not be torn down and rebuilt every
  // time the reader crosses the bottom.
  const at = useRef(pinned);
  at.current = pinned;

  // Only a message still being written can grow; anything else is final the
  // moment it lands, so the split is exactly one card wide. Declared before
  // the follow effects below — they gate following on it.
  const last = items.length > 0 ? items[items.length - 1] : undefined;
  const live = last?.t === "say" && !last.done ? last : undefined;
  const blocks = useBlocks(items, live ? items.length - 1 : items.length, revision);

  // The turn, rather than the shape of its last card, decides whether growth is
  // live. Bash progress and compaction can grow without an unfinished `say`.
  // Keeping this in a ref lets the one ResizeObserver survive state changes.
  const runningAt = useRef(running);
  runningAt.current = running;
  const wasRunning = useRef(false);

  // Set while a follow is scrolling, so the resize it causes is not read as new
  // content arriving.
  const self = useRef(false);
  // When the reader last touched an input device. Coming back to the bottom
  // only resumes the follow if they are the one who went there.
  const gesture = useRef(0);
  const wasAt = useRef(0);
  // Scroll events before this moment are the browser's, not the reader's.
  const quiet = useRef(0);

  // Scrolls inside the layout pass, not on the next frame. Deferring it left a
  // window where the DOM had grown and the scroller had not moved yet, and the
  // reveal clock — which appends characters on its own rAF — kept reopening it:
  // two loops chasing each other, measured as the distance to the bottom
  // swinging 0→142px through the whole stream. That swing is the jitter.
  const follow = useCallback(() => {
    self.current = true;
    end.current?.scrollIntoView({ block: "end" });
    requestAnimationFrame(() => {
      self.current = false;
    });
  }, []);

  // "Open the session at the latest message" cannot be one scrollIntoView:
  // with the follow gated on running work, the blocks that mount around the
  // landing viewport correct the flow's height after that single pass and
  // leave the real bottom below the fold. So the initial landing re-follows
  // frame by frame until the flow height stops changing — mounted blocks are
  // then all real, and the viewport is where the newest content actually is.
  // Once stable it hands back to the ordinary gates: later block mounts during
  // idle scrolling must not yank the reader again (see the ResizeObserver).
  const initBottom = useCallback(() => {
    if (!at.current) return;
    let last = -1;
    let stable = 0;
    const tick = () => {
      const root = scroll.current;
      if (!root || !at.current) return;
      const h = root.scrollHeight;
      if (h === last) {
        if (++stable >= 3) return;
      } else {
        stable = 0;
        last = h;
      }
      follow();
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  }, [follow]);

  useEffect(() => {
    const onSelect = () => {
      const sel = document.getSelection();
      const root = scroll.current;
      if (!root || !sel || sel.isCollapsed || sel.rangeCount === 0) {
        setHeld((prev) => (prev.size ? new Set() : prev));
        return;
      }
      const range = sel.getRangeAt(0);
      if (!root.contains(range.commonAncestorContainer)) return;
      const next = new Set<number>();
      root.querySelectorAll(".chunk").forEach((el, i) => {
        if (range.intersectsNode(el)) next.add(i);
      });
      setHeld((prev) => (prev.size === next.size && [...next].every((i) => prev.has(i)) ? prev : next));
    };
    document.addEventListener("selectionchange", onSelect);
    return () => document.removeEventListener("selectionchange", onSelect);
  }, [scroll]);

  // Following is about intent. Two things carry it, and neither alone is
  // enough. The input devices are unambiguous — a wheel, a key, a drag on the
  // scrollbar is the reader, always — and they release immediately, without
  // waiting for a position test that virtualisation makes unreliable. But a
  // scroll can also arrive with no gesture at all (a screen reader moving the
  // cursor, the browser's own find), and for those the position is the only
  // evidence there is: an upward move that leaves the bottom behind is the
  // reader, one that stays inside the margin is the transcript growing.
  // Zero, not now: this stamp is what lets the bottom marker resume the follow,
  // and a gesture that just left the bottom must not also license going back to
  // it. Only a downward one does.
  const release = useCallback(() => {
    gesture.current = 0;
    if (!at.current) return;
    at.current = false;
    setPinned(false);
    onPinned(false);
  }, [onPinned]);

  useEffect(() => {
    const root = scroll.current;
    if (!root) return;
    const mark = () => {
      gesture.current = performance.now();
    };
    let pointerY: number | null = null;
    const onPointerDown = (e: PointerEvent) => {
      pointerY = e.clientY;
    };
    const onPointerMove = (e: PointerEvent) => {
      if (pointerY === null || e.buttons === 0 || Math.abs(e.clientY - pointerY) <= 3) return;
      mark();
    };
    const onPointerEnd = () => {
      pointerY = null;
    };
    const onWheel = (e: WheelEvent) => (e.deltaY < 0 ? release() : mark());
    const onKey = (e: KeyboardEvent) => {
      if (["ArrowUp", "PageUp", "Home"].includes(e.key)) release();
      else if (["ArrowDown", "PageDown", "End", " "].includes(e.key)) mark();
    };
    // Reading scrollTop is free; scrollHeight and clientHeight force a layout,
    // which is why they are read only here — while following, on an upward
    // event — and never per frame.
    const onScroll = () => {
      const top = root.scrollTop;
      const up = top < wasAt.current - 2;
      wasAt.current = top;
      const now = performance.now();
      const recentGesture = gesture.current > 0 && now - gesture.current <= 400;
      if (!shouldReleaseTranscriptFollow({
        movingUp: up,
        selfScrolling: self.current,
        pinned: at.current,
        quiet: now < quiet.current,
        distanceFromBottom: root.scrollHeight - top - root.clientHeight,
        running: runningAt.current,
        recentGesture,
      })) return;
      release();
    };
    root.addEventListener("wheel", onWheel, { passive: true });
    root.addEventListener("keydown", onKey);
    root.addEventListener("pointerdown", onPointerDown);
    addEventListener("pointermove", onPointerMove);
    addEventListener("pointerup", onPointerEnd);
    addEventListener("pointercancel", onPointerEnd);
    root.addEventListener("touchmove", mark, { passive: true });
    root.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      root.removeEventListener("wheel", onWheel);
      root.removeEventListener("keydown", onKey);
      root.removeEventListener("pointerdown", onPointerDown);
      removeEventListener("pointermove", onPointerMove);
      removeEventListener("pointerup", onPointerEnd);
      removeEventListener("pointercancel", onPointerEnd);
      root.removeEventListener("touchmove", mark);
      root.removeEventListener("scroll", onScroll);
    };
  }, [scroll, onPinned, release]);

  // One observer for every block, not one per block. Hundreds of separate
  // observers did not reliably report a block leaving — blocks stayed mounted
  // 400,000px above the viewport — and each one is per-frame work of its own.
  // A single observer watching many targets is what the API is for.
  const watchers = useRef(new Map<Element, (near: boolean) => void>());
  const lens = useRef<IntersectionObserver | null>(null);

  // Not while hidden: nothing intersects a display:none root, so the observer
  // would report every block as far away and unmount the entire transcript.
  // Coming back would then have to rebuild it from estimated heights under a
  // scroll position that no longer means anything. A pane on another tab keeps
  // what it had — that is the whole point of leaving it mounted.
  useEffect(() => {
    const root = scroll.current;
    if (!root || hidden) return;
    // Two screens of margin: a block is mounted well before it can be scrolled
    // to, so reaching it never waits on a render.
    const obs = new IntersectionObserver(
      (entries) => {
        for (const e of entries) watchers.current.get(e.target)?.(e.isIntersecting);
      },
      { root, rootMargin: "200% 0px" },
    );
    lens.current = obs;
    for (const el of watchers.current.keys()) obs.observe(el);
    return () => {
      obs.disconnect();
      lens.current = null;
    };
  }, [scroll, hidden]);

  // Stable, so a block subscribes once for its lifetime.
  const watch = useCallback((el: Element, cb: (near: boolean) => void) => {
    watchers.current.set(el, cb);
    lens.current?.observe(el);
    return () => {
      watchers.current.delete(el);
      lens.current?.unobserve(el);
    };
  }, []);

  // Coming back to the bottom resumes it. Watching a marker at the end of the
  // flow answers that without measuring the scroller, which following a live
  // answer would otherwise do on every frame.
  useEffect(() => {
    const marker = end.current;
    const root = scroll.current;
    if (!marker || !root || hidden) return;
    const io = new IntersectionObserver(
      ([e]) => {
        if (!e.isIntersecting) return;
        // The marker crossing back into view is not by itself a reason to
        // resume: blocks mounting and unmounting move it past this edge on
        // their own, and every one of those was yanking the reader back down.
        // Only a hand on the wheel counts, and only just now.
        if (performance.now() - gesture.current > 400 && performance.now() > quiet.current) return;
        at.current = true;
        setPinned(true);
        onPinned(true);
      },
      { root, rootMargin: "0px 0px 48px 0px" },
    );
    io.observe(marker);
    return () => io.disconnect();
  }, [scroll, hidden, onPinned]);

  // A hidden container scrolls nothing: scrollIntoView is a no-op there, and
  // every block unmounts because nothing intersects a display:none root. So
  // coming back has to do two things. Restore the follow — otherwise the
  // transcript sits where you left it, thousands of pixels above what arrived
  // meanwhile. And ignore the scroll events of the next few frames: putting
  // scrollTop back and remounting the blocks both move it, and reading either
  // as "the reader scrolled up" is what silently ended the follow.
  useEffect(() => {
    if (hidden) return;
    quiet.current = performance.now() + 400;
    if (at.current) initBottom();
  }, [hidden, initBottom]);

  // Before paint: every transcript change made by a live turn follows, including
  // tool progress/results, compaction and approval cards. Idle layout changes
  // stay put, and a reader who scrolled up has already cleared `pinned`.
  useLayoutEffect(() => {
    if (shouldFollowTranscript(pinned, running)) follow();
  }, [items, pinned, running, follow]);

  // turn_done may append the final receipt in the same render that clears
  // running. Give that boundary one last follow, then idle geometry is ignored.
  useLayoutEffect(() => {
    if (!running && wasRunning.current && at.current) follow();
    wasRunning.current = running;
  }, [running, follow]);

  // A mark's message may be inside an unmounted block, which has no node to
  // scroll to. Land on the block first — that always exists, holding its own
  // height — and the observer mounts it because it is now in range; the second
  // pass then puts the message itself under the reader. Marked as a gesture,
  // or the follow would read this scroll as the transcript moving and stay
  // pinned to the bottom the reader just left.
  const hitTimers = useRef(new WeakMap<HTMLElement, number>());
  const jumpSeq = useRef(0);
  // 跳转期间钉住目标块（与选区 held 同一机制）：虚拟块随滚动卸载，刚滚进
  // 视野的命中词会随之失去布局盒 —— 重扫 rect 0×0，高亮与定位一起失效，
  // stable 时连目标卡都不在 DOM（find.jump_stable targetTop=null 的实测
  // 来源）。导航中 + 稳定余量内，目标块必须留在 DOM。
  const [jumpHeld, setJumpHeld] = useState<Set<number>>(new Set());
  const jumpHoldTimers = useRef(new Map<number, number>());
  // 当前查找词的小写快照：jumpTo 定义在 query 状态声明之前，闭包直接抓
  // query 会撞上 used-before-declaration —— 用 ref 中转，effect 里随词更新。
  const needleRef = useRef("");
  const jumpTo = useCallback(
    (mark: RailMark) => {
      const nav = ++jumpSeq.current;
      const isCurrent = () => nav === jumpSeq.current;
      findDebug("find.jump_start", {
        nav,
        id: mark.id,
        row: mark.at,
        block: mark.block,
        within: mark.within,
        of: mark.of,
        k: mark.k ?? 0,
        needle: needleRef.current,
      });
      const root = scroll.current;
      const inner = flow.current;
      if (!root || !inner) {
        findDebug("find.jump_no_viewport", { nav, hasRoot: !!root, hasFlow: !!inner });
        return;
      }
      // 钉住目标块 2s：settle/reveal 的多帧滚动全部发生在真实挂载的卡上，
      // 结束后照常虚拟化。连续跳同一块时重置定时器，块保持钉住。
      const holdBlock = mark.block;
      const prevHold = jumpHoldTimers.current.get(holdBlock);
      if (prevHold) clearTimeout(prevHold);
      jumpHoldTimers.current.set(holdBlock, window.setTimeout(() => {
        jumpHoldTimers.current.delete(holdBlock);
        setJumpHeld((prev) => {
          if (!prev.has(holdBlock)) return prev;
          const next = new Set(prev);
          next.delete(holdBlock);
          return next;
        });
      }, 2000));
      setJumpHeld((prev) => {
        if (prev.has(holdBlock)) return prev;
        const next = new Set(prev);
        next.add(holdBlock);
        return next;
      });
      gesture.current = 0;
      at.current = false;
      setPinned(false);
      onPinned(false);
      // Measured against the scroller, not offsetTop: the nearest positioned
      // ancestor is .pane, which does not scroll, so offsetTop answers "where
      // in the window" — writing that back as scrollTop barely moves anything.
      const topOf = (el: HTMLElement) => el.getBoundingClientRect().top - root.getBoundingClientRect().top + root.scrollTop;
      const chunk = inner.querySelectorAll<HTMLElement>(".chunk")[mark.block];
      findDebug("find.jump_chunk", {
        nav,
        found: !!chunk,
        chunkCount: inner.querySelectorAll<HTMLElement>(".chunk").length,
        block: mark.block,
        scrollTop: root.scrollTop,
      });
      if (chunk) root.scrollTop = topOf(chunk) + (mark.of > 1 ? (mark.within / mark.of) * chunk.offsetHeight : 0) - 12;
      const settle = (tries: number) => {
        if (!isCurrent()) return;
        const el = inner.querySelector<HTMLElement>(`[data-item="${CSS.escape(mark.id)}"]`);
        if (el) {
          findDebug("find.jump_target_mounted", {
            nav,
            tries,
            id: mark.id,
            dataItem: el.getAttribute("data-item"),
            top: topOf(el),
            scrollTop: root.scrollTop,
          });
          root.scrollTop = topOf(el) - 12;
          // 卡片对齐后，把命中词本身带进视野：命中可能在很长的工具输出
          // 深处（Bash 收起、out-clip 截断、term 横向超宽），只对齐卡片顶
          // 部时它在屏幕外 —— 第一眼看不到就要找半天。高亮 Range 已由
          // 正文补画建立；折叠的先展开（forceOpen 链会做，这里等它），
          // 然后沿命中词的祖先链把每个滚动容器（含横向）都滚到让它可见。
          const needle = needleRef.current;
          const reveal = (tries2: number, stabilize = true) => {
            if (!isCurrent() || !needle) return;
            const nodes = matchingSearchTextNodes(el, needle, true);
            // 一遍扫出两个落点：导航要的第 k 处（spot）与卡内第一处（first）。
            // 第 k 处此刻不在 DOM（截断/折叠未就绪）时回退第一处 —— 可见优先，
            // 宁肯定位到近旁一处亮起来，也不要停在卡片顶什么都不亮。
            const want = mark.k ?? 0;
            let seen = 0;
            let first: { node: Node; at: number } | null = null;
            let spot: { node: Node; at: number } | null = null;
            for (const node of nodes) {
              const text = node.nodeValue ?? "";
              const low = text.toLocaleLowerCase();
              for (let at = low.indexOf(needle); at >= 0; at = low.indexOf(needle, at + needle.length)) {
                if (!first) first = { node, at };
                if (!spot && seen === want) spot = { node, at };
                seen++;
              }
            }
            const picks: { node: Node; at: number }[] = [];
            if (spot) picks.push(spot);
            if (first && first !== spot) picks.push(first);
            if (tries2 === 30 || tries2 === 0) {
              findDebug("find.jump_reveal_scan", {
                nav,
                tries: tries2,
                want,
                seen,
                spot: !!spot,
                first: !!first,
                picks: picks.length,
              });
            }
            for (const pick of picks) {
              if (!isCurrent()) return;
              const text = pick.node.nodeValue ?? "";
              const r = document.createRange();
              r.setStart(pick.node, pick.at);
              r.setEnd(pick.node, Math.min(text.length, pick.at + needle.length));
              let box = r.getBoundingClientRect();
              if (box.width === 0 || box.height === 0) continue;
              for (
                let sc: HTMLElement | null = r.startContainer.parentElement;
                sc && sc !== inner;
                sc = sc.parentElement
              ) {
                if (sc.scrollWidth > sc.clientWidth + 1 || sc.scrollHeight > sc.clientHeight + 1) {
                  const sb = sc.getBoundingClientRect();
                  const style = getComputedStyle(sc);
                  const left = sb.left + sc.clientLeft;
                  const top = sb.top + sc.clientTop;
                  if (/auto|scroll/.test(style.overflowX) && sc.scrollWidth > sc.clientWidth + 1) {
                    sc.scrollLeft += revealDelta(box.left, box.right, left, left + sc.clientWidth);
                  }
                  if (/auto|scroll/.test(style.overflowY) && sc.scrollHeight > sc.clientHeight + 1) {
                    sc.scrollTop += revealDelta(box.top, box.bottom, top, top + sc.clientHeight);
                  }
                  box = r.getBoundingClientRect();
                }
              }
              // The outer viewport must also reveal a hit deep in long output.
              const viewport = root.getBoundingClientRect();
              const top = viewport.top + root.clientTop;
              root.scrollTop += revealDelta(box.top, box.bottom, top, top + root.clientHeight);
              findDebug("find.jump_reveal_done", {
                nav,
                tries: tries2,
                spot: pick === spot,
                boxTop: box.top,
                boxBottom: box.bottom,
                scrollTop: root.scrollTop,
              });
              // 挂载/展开后虚拟块可能还会再改一次高度。用两个后续帧重新
              // 计算命中位置，并且只允许当前导航继续写 scrollTop。
              const settleFinal = (passes: number) => {
                if (!isCurrent()) return;
                if (passes <= 0) {
                  const latest = inner.querySelector<HTMLElement>(`[data-item="${CSS.escape(mark.id)}"]`);
                  const rect = latest?.getBoundingClientRect();
                  findDebug("find.jump_stable", {
                    nav,
                    id: mark.id,
                    scrollTop: root.scrollTop,
                    targetTop: rect?.top ?? null,
                    targetBottom: rect?.bottom ?? null,
                  });
                  return;
                }
                requestAnimationFrame(() => {
                  if (!isCurrent()) return;
                  // 不再递归创建稳定检查，只重跑一次命中词 reveal。
                  reveal(0, false);
                  settleFinal(passes - 1);
                });
              };
              if (stabilize) requestAnimationFrame(() => settleFinal(2));
              return;
            }
            if (tries2 > 0) requestAnimationFrame(() => reveal(tries2 - 1, stabilize));
            else if (isCurrent()) findDebug("find.jump_reveal_exhausted", { nav, want, seen });
          };
          requestAnimationFrame(() => reveal(30));
          // 连续跳到同一张卡时清掉上一轮的摘除定时器 —— 否则旧定时器会把
          // 新一轮高亮提前掐掉，看起来像高亮没生效。
          const oldTimer = hitTimers.current.get(el);
          if (oldTimer) clearTimeout(oldTimer);
          el.setAttribute("data-hit", "");
          hitTimers.current.set(el, window.setTimeout(() => {
            el.removeAttribute("data-hit");
            hitTimers.current.delete(el);
          }, 1300));
          return;
        }
        if (tries > 0) requestAnimationFrame(() => settle(tries - 1));
        else findDebug("find.jump_target_exhausted", { nav, id: mark.id, block: mark.block });
      };
      // 40 帧 ≈ 660ms：命中在折叠思考里时，details 展开和输出自动展开都要
      // 等挂载完成 —— 6 帧等到卡顶就停，词还在屏幕外，看起来像定位错了。
      requestAnimationFrame(() => settle(40));
    },
    [scroll, flow, onPinned],
  );

  // "Back to latest" cannot just write scrollTop once: where the bottom is
  // changes as blocks mount under it. The same chain that lands an opened
  // session on the newest message carries it the rest of the way.
  useEffect(() => {
    if (!jump) return;
    at.current = true;
    setPinned(true);
    onPinned(true);
    initBottom();
  }, [jump, initBottom, onPinned]);

  // Blocks mounting/unmounting and a changing viewport can move the bottom out
  // from under an event-only follow. Watch both content and scroller geometry:
  // this covers tool growth, font arrival, a window resize and composer drag.
  // Only live-turn geometry follows, preserving the idle anti-jump guard.
  useEffect(() => {
    const el = flow.current;
    const root = scroll.current;
    if (!el || !root) return;
    const ro = new ResizeObserver(() => {
      if (shouldFollowTranscript(at.current, runningAt.current)) follow();
    });
    ro.observe(el);
    ro.observe(root);
    return () => ro.disconnect();
  }, [scroll, follow]);

  // Only a message still being written can grow; anything else is final the
  // moment it lands, so the split is exactly one card wide.
  const rowProps = { onApprove, onAnswer, onForget, onExtInvoke, takeovers, onExtSubmit, onPrepareRewind, onCommitRewind, onUndoRewind, onPrepareFileRevert, onCommitFileRevert, waitHintEnabled, timestampsEnabled };

  // 会话内查找：命中按行聚合成一颗颗青点（一行多处时记数），位置信息与主
  // 刻度同一套 block/within/of —— 跳转直接复用 jumpTo：先落块、再 settle
  // 到行，行的 data-hit 闪烁就是"你在这里"。
  const [findOpen, setFindOpen] = useState(false);
  const [query, setQuery] = useState("");
  // Ctrl+F 是开关：开着再按就是关，不必去找搜索框上的 ×。每次脉冲都清空
  // 查询词 —— 关闭时收掉命中轨道，重开是一次新的查找。
  // 脉冲只消费一次：seenFindPulse 记住已处理的脉冲值。findActive 留在依赖
  // 里，但未聚焦的 pane 也领走脉冲（记下序号）——否则切 tab/开新页时
  // findActive 翻 true 会重放旧脉冲，把搜索框在每一页上自动弹开。
  const seenFindPulse = useRef(0);
  useEffect(() => {
    if (findPulse === seenFindPulse.current) return;
    seenFindPulse.current = findPulse;
    if (findPulse > 0 && findActive) {
      setFindOpen((v) => !v);
      setQuery("");
    }
  }, [findPulse, findActive]);
  const closeFind = useCallback(() => { setQuery(""); setFindOpen(false); }, []);
  // 跳转定位读这份快照把命中词滚进视野；随查询词即时更新。
  useEffect(() => {
    needleRef.current = query.trim().toLocaleLowerCase();
  }, [query]);
  // Esc 随时能关掉查找，不要求焦点还停在搜索框里：capture 挂在 window 上，
  // 先于 App 的 Esc（running 时取消回合）—— 查找开着时 Esc 的语义就是
  // 「取消查找」，不能落到取消回合上。
  useEffect(() => {
    if (!findOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopPropagation();
      closeFind();
    };
    addEventListener("keydown", onKey, true);
    return () => removeEventListener("keydown", onKey, true);
  }, [findOpen, closeFind]);
  const hitMarks: RailMark[] = useMemo(() => {
    if (!query.trim()) return [];
    const found = search(items, query);
    // 逐命中一条：同一张卡里的每一处各是一条 mark（k 记卡内序号），
    // 导航计数与箭头因此按「处」走；线、泡泡、点击跳转共用这一条序列。
    const byRow = new Map<number, number[]>();
    for (const h of found) {
      const list = byRow.get(h.row);
      if (list) list.push(h.at);
      else byRow.set(h.row, [h.at]);
    }
    const out: RailMark[] = [];
    for (const [row, ats] of byRow) {
      const it = items[row];
      if (!it) continue;
      const parts = saidBy(it).filter(Boolean);
      const full = parts.join("\n");
      const b = Math.floor(row / BLOCK);
      ats.forEach((at, k) => {
        const at0 = Math.min(at, Math.max(0, full.length - 1));
        const ctx = full.slice(Math.max(0, at0 - 30), at0 + 66).replace(/\s+/g, " ").trim();
        out.push({
          id: it.id,
          text: ctx || full.slice(0, 96),
          k,
          at: row,
          block: b,
          within: row - b * BLOCK,
          of: blocks[b]?.length ?? 1,
          files: 0,
        });
      });
    }
    return out;
  }, [items, query, blocks]);

  useEffect(() => {
    if (!findOpen) return;
    findDebug("find.results", {
      query,
      total: hitMarks.length,
      itemCount: items.length,
      mountedItems: flow.current?.querySelectorAll("[data-item]").length ?? 0,
    });
  }, [findOpen, query, hitMarks.length, items.length]);

  // 命中词高亮：真 mark 元素包裹（真节点渲染，任何内核都不会"注册了却不
  // 画"）。曾经的 CSS Highlight API 双路径已弃 —— 探测只能证明对象存在，
  // 本机 WebView2 上 set 注册表后静默不重绘，正文永远不亮；见 effect 内
  // 注释。mark 的"整树闪烁"老毛病靠增量化解决：只包没包上的卡。
  // 当前命中的具体一处：卡 id + 卡内序号 k（与逐命中导航同一把尺子）。
  // 高亮只把这一处标成"当前"（橙色），不再整卡变浓 —— 同卡内按 ↓ 时
  // 橙色跟着序号走，而不是整卡一起变色。
  const [hitSpot, setHitSpot] = useState<{ id: string; k: number } | null>(null);
  // paint 增量标记：上一次包进 mark 的查询词（小写）。变了才全量拆包重包。
  const lastNeedleRef = useRef("");
  // 每张卡应有的 mark 数（数据层命中数）。DOM 里实际包上的 mark 数必须与
  // 它一致 —— React 重渲染可能弄丢部分 mark，只看"有没有"看不见半损，
  // 卡内序号一错位，橙色就标到别的词上，计数与高亮对不上。
  const hitCountById = useMemo(() => {
    const m = new Map<string, number>();
    for (const mk of hitMarks) m.set(mk.id, (m.get(mk.id) ?? 0) + 1);
    return m;
  }, [hitMarks]);
  useEffect(() => {
    const needle = query.trim().toLocaleLowerCase();
    // mark 是唯一路径 —— 曾依赖 CSS Highlight API（typeof Highlight 探测
    // 通过就走 API）：本机 WebView2 上注册表 set 后静默不重绘，Range 布局
    // 盒存在、在视口内，正文就是不画。探测只能证明"对象存在"，证明不了
    // "会绘制"，于是 mark 兜底永远轮不到 —— 高亮整体缺失。
    // "整树闪烁"的老毛病一并治掉：不再每次 paint 全量拆包重包，只有还没
    // 包上的卡才包；查询词变化才全量拆；"当前命中"只在已包好的 mark 之间
    // 挪 on 标记。React 换掉某张卡的文本节点（mark 丢失）时 MutationObserver
    // 会叫 paint 自动补包 —— 自愈，不用记状态。
    let selfMut = false;
    const selfMutBlink = () => {
      selfMut = true;
      window.setTimeout(() => { selfMut = false; }, 0);
    };
    const unwrapAll = () => {
      const inner = flow.current;
      if (!inner) return;
      selfMutBlink();
      inner.querySelectorAll("mark[data-find]").forEach((m) => {
        const parent = m.parentNode;
        if (!parent) return;
        parent.replaceChild(document.createTextNode(m.textContent ?? ""), m);
      });
    };
    const wrapCard = (card: HTMLElement) => {
      const nodes = matchingSearchTextNodes(card, needle);
      for (const node of nodes) {
        const text = node.nodeValue ?? "";
        const low = text.toLocaleLowerCase();
        const frag = document.createDocumentFragment();
        let cursor = 0;
        for (let at = low.indexOf(needle); at >= 0; at = low.indexOf(needle, cursor)) {
          if (at > cursor) frag.appendChild(document.createTextNode(text.slice(cursor, at)));
          const mark = document.createElement("mark");
          mark.setAttribute("data-find", "");
          mark.appendChild(document.createTextNode(text.slice(at, at + needle.length)));
          frag.appendChild(mark);
          cursor = at + needle.length;
        }
        if (cursor < text.length) frag.appendChild(document.createTextNode(text.slice(cursor)));
        node.parentNode?.replaceChild(frag, node);
      }
    };
    const paint = () => {
      const inner = flow.current;
      if (!inner) return;
      if (!findOpen || !needle) {
        unwrapAll();
        return;
      }
      selfMutBlink();
      if (lastNeedleRef.current !== needle) {
        lastNeedleRef.current = needle;
        unwrapAll();
      }
      // 当前命中换位：旧的 on 降级、新位升 on —— 不拆不包，瞬时完成。
      inner.querySelectorAll('mark[data-find="on"]').forEach((m) => {
        m.setAttribute("data-find", "");
      });
      // 只处理转录流直属卡片。嵌套工具属于父 item；若再按子 tool id
      // 处理一次，会把父卡刚包好的 mark 当成“子卡多余高亮”拆掉。
      const cards = inner.querySelectorAll<HTMLElement>(":scope > .chunk > [data-item], :scope > [data-item]");
      for (const el of Array.from(cards)) {
        // 流式中的卡片文本每帧被 React 改写，包进去会跟 diff 打架出内容
        // 重复 —— 等定稿后由 MutationObserver 补包。
        if (live && el.getAttribute("data-item") === live.id) continue;
        const id = el.getAttribute("data-item") ?? "";
        const isSpot = hitSpot !== null && id === hitSpot.id;
        const want = hitCountById.get(id) ?? 0;
        const existing = el.querySelectorAll("mark[data-find]");
        // 半损自愈：重渲染弄丢部分 mark 时"还有 mark"会跳过补包，卡内序号
        // 从此错位 —— 数量对不上就整卡拆包重包，保证 [hitSpot.k] 数的与
        // 导航计数是同一份序列。
        if (existing.length !== want) {
          existing.forEach((m) => {
            const parent = m.parentNode;
            if (parent) parent.replaceChild(document.createTextNode(m.textContent ?? ""), m);
          });
          wrapCard(el);
        }
        if (isSpot) {
          const target = el.querySelectorAll("mark[data-find]")[hitSpot.k];
          if (target) target.setAttribute("data-find", "on");
        }
      }
    };
    const t = window.setTimeout(() => requestAnimationFrame(paint), 100);
    // 虚拟块随滚动挂载/卸载、跳转 settle 落块 —— DOM 变了就补画，词不能
    // 只亮在挂载时机赶巧的那些卡上。防抖兜住流式期间的频繁变更。
    let moT = 0;
    const mo = new MutationObserver(() => {
      if (selfMut) return;
      clearTimeout(moT);
      moT = window.setTimeout(() => requestAnimationFrame(paint), 180);
    });
    if (findOpen && needle && flow.current) {
      mo.observe(flow.current, { childList: true, subtree: true });
    }
    return () => { clearTimeout(t); clearTimeout(moT); mo.disconnect(); };
  }, [findOpen, query, hitSpot, hitCountById, revision, live]);

  // What you said, and where it sits. Derived from the same blocks the
  // transcript renders, so a mark always knows which block holds it — that is
  // what makes it locatable while the message itself is unmounted.
  const marks: RailMark[] = [];
  blocks.forEach((block, b) =>
    block.forEach((it, i) => {
      if (it.t !== "user") return;
      marks.push({
        id: it.id,
        text: it.text,
        at: b * BLOCK + i,
        block: b,
        within: i,
        of: block.length,
        files: checkpoints.get(it.id)?.files ?? 0,
      });
    }),
  );

  // 有命中的消息集合：驱动工具卡自动展开（命中落在折叠的输出里，不展开
  // 就看不见）。键是 item id，值随 hitMarks 换词重建。
  const hitIds = useMemo(() => new Set(hitMarks.map((m) => m.id)), [hitMarks]);

  return (
    <div
      className="scroll"
      id="flowScroll"
      data-pane="flow"
      ref={scroll}
      hidden={hidden}
    >
      <Rail
        marks={marks}
        total={items.length}
        scroll={scroll}
        flow={flow}
        onJump={jumpTo}
        onGrab={release}
        bound={!hidden}
        findOpen={findOpen}
        query={query}
        hits={hitMarks}
        onQuery={(q) => { setHitSpot(null); setQuery(q); }}
        onFindClose={closeFind}
        onHitJump={(m) => {
          findDebug("find.dispatch_jump", {
            id: m.id,
            row: m.at,
            block: m.block,
            within: m.within,
            k: m.k ?? 0,
            text: m.text,
          });
          setHitSpot({ id: m.id, k: m.k ?? 0 });
          jumpTo(m);
        }}
      />
      <div className="flow-edge" aria-hidden="true" />
      {/* 空转录是「窗口的空白」，壁纸该在那儿；一有内容它就是内容了。 */}
      <div className="flow" ref={flow} data-empty={items.length === 0 ? "" : undefined}>
        {items.length === 0 && (
          <Hero onPick={onSuggest} needsProject={needsProject} onOpen={onOpenProject} onKeep={onKeepHere} />
        )}
        {blocks.map((block, i) => (
          <Block
            key={i}
            items={block}
            checkpoints={checkpoints}
            watch={watch}
            // The block a new card lands in has no measured height yet, so it
            // mounts without waiting for the observer's first callback.
            eager={i === blocks.length - 1}
            keep={held.has(i) || jumpHeld.has(i)}
            hitIds={hitIds}
            {...rowProps}
          />
        ))}
        {live && <Row it={live} {...rowProps} cp={checkpoints.get(live.id)} searchHit={hitIds.has(live.id)} />}
        {waiting.ttftSince && <Await retry={waiting.retry} />}
        <div ref={end} className="flow-end" aria-hidden="true" />
      </div>
    </div>
  );
}

// Off-screen cards leave the DOM entirely, holding their place with the height
// they last measured. content-visibility already spared them layout and paint;
// this is about the cost of existing at all — at 4000 turns the nodes alone put
// 300k of them and 111MB behind a window nobody can see through.
const Block = memo(function Block({
  items,
  checkpoints,
  watch,
  eager,
  keep,
  hitIds,
  ...rowProps
}: {
  items: Item[];
  checkpoints: Map<string, Checkpoint>;
  watch: (el: Element, cb: (near: boolean) => void) => () => void;
  eager: boolean;
  // The selection reaches into this block, so it stays mounted however far
  // off-screen it scrolls.
  keep: boolean;
  // 有命中的 item id 集合：换词重建，驱动工具卡自动展开。
  hitIds: Set<string>;
} & RowHandlers) {
  const box = useRef<HTMLDivElement>(null);
  const [near, setNear] = useState(eager);
  const tall = useRef(0);

  useEffect(() => (box.current ? watch(box.current, setNear) : undefined), [watch]);

  // Measured while mounted so the placeholder that replaces it is exactly as
  // tall — otherwise unmounting above the viewport would jerk the scroll.
  useLayoutEffect(() => {
    if (near && box.current) tall.current = box.current.offsetHeight;
  });

  return (
    <div
      className="chunk"
      ref={box}
      style={near || keep ? undefined : { height: `${tall.current || estimateBlockHeight(items)}px` }}
    >
      {(near || keep) && items.map((it) => <Row key={it.id} it={it} {...rowProps} cp={checkpoints.get(it.id)} searchHit={hitIds.has(it.id)} />)}
    </div>
  );
});

interface RowHandlers {
  onApprove: Props["onApprove"];
  onAnswer: Props["onAnswer"];
  onForget: Props["onForget"];
  onExtInvoke: Props["onExtInvoke"];
  takeovers: Record<string, ExtensionSurface>;
  onExtSubmit: Props["onExtSubmit"];
  onPrepareRewind: Props["onPrepareRewind"];
  onCommitRewind: Props["onCommitRewind"];
  onUndoRewind: Props["onUndoRewind"];
  onPrepareFileRevert: Props["onPrepareFileRevert"];
  onCommitFileRevert: Props["onCommitFileRevert"];
  waitHintEnabled?: boolean;
  timestampsEnabled?: boolean;
  // 会话内查找命中落在这条 item 上（工具卡据此自动展开输出）。
  searchHit?: boolean;
}

// A streamed token replaces one item and leaves the rest identical, so the rest
// must not re-render: at a working session's length that walk cost more per
// chunk than parsing the message did.
const Row = memo(function Row({
  it,
  onApprove,
  onForget,
  onAnswer,
  onExtInvoke,
  takeovers,
  onExtSubmit,
  cp,
  onPrepareRewind,
  onCommitRewind,
  onUndoRewind,
  onPrepareFileRevert,
  onCommitFileRevert,
  waitHintEnabled,
  timestampsEnabled,
  searchHit,
}: RowHandlers & { it: Item; cp?: Checkpoint }) {
  switch (it.t) {
    case "user":
      return <UserCard item={it} cp={cp} timestampsEnabled={timestampsEnabled} onPrepareRewind={onPrepareRewind} onCommitRewind={onCommitRewind} onUndoRewind={onUndoRewind} />;
    case "say":
      // Reasoning arrives long before the first answer token on a thinking
      // model. Gating the card on text meant all of it stayed invisible and
      // then landed at once. An empty card is still not a message, so a turn
      // that produced neither draws nothing.
      return it.text.trim() || it.reasoning?.trim() ? <SayCard item={it} /> : null;
    case "tool":
      // The ask tool also raises ask_request, which carries the id /answer
      // needs. Drawing the tool call too put two copies of the same question on
      // screen, each answerable.
      return it.tool.name === "ask" ? null : (
        <ToolCard
            itemId={it.id}
            tool={it.tool}
            running={it.running}
            children={it.children}
            takeover={it.tool.id ? takeovers[`tool:${it.tool.id}`] : undefined}
            onExtInvoke={onExtInvoke}
            waitHintEnabled={waitHintEnabled}
            onPrepareFileRevert={onPrepareFileRevert}
            onCommitFileRevert={onCommitFileRevert}
            searchHit={searchHit}
          />
      );
    case "reads":
      return <ReadsCard tools={it.tools} />;
    case "guardian":
      return <GuardianCard g={it.g} />;
    case "approval":
      return <ApprovalCard item={it} onApprove={onApprove} />;
    case "ask":
      return <AskCard item={it} onAnswer={onAnswer} />;
    case "compaction":
      return <CompactionCard c={it.c} done={it.done} />;

    case "remember":
      return <RememberCard m={it.m} forgotten={it.forgotten} onForget={(name) => onForget(it.id, name)} />;
    case "receipt":
      return <ReceiptCard r={it.r} />;
    case "extension":
      return <ExtensionCard ext={it.ext} onInvoke={onExtInvoke} onSubmit={onExtSubmit} />;
    case "notice":
      return <NoticeCard item={it} />;
  }
});

function Await({ retry }: { retry?: { attempt: number; max: number } }) {
  const [secs, setSecs] = useState(0);
  useEffect(() => {
    const t = setInterval(() => setSecs((v) => v + 0.1), 100);
    return () => clearInterval(t);
  }, []);
  return (
    <div className="await" data-retry={retry ? "" : undefined}>
      <i />
      <i />
      <i />
      <span className="t">
        {retry
          ? t("连接在响应头前断了，重试 {attempt}/{max} · {secs}s", { attempt: retry.attempt, max: retry.max, secs: decimals(secs, 1) })
          : t("等待回包 {secs}s", { secs: decimals(secs, 1) })}
      </span>
    </div>
  );
}

const SUGGESTIONS = [
  "把这个仓库跑一遍测试，把失败的那几个定位到具体文件",
  "读一遍最近三次提交，告诉我哪里的改动风险最高",
  "查一下这个项目的缓存命中率为什么会掉",
];

interface HeroProps {
  onPick: (text: string) => void;
  needsProject: boolean;
  onOpen: () => void;
  onKeep: () => void;
}

// 没有项目时那三条建议说的是「这个仓库」，而这个窗口的根只是它碰巧启动的地方 ——
// 建议本身就不成立。同一块地方换成这次真正该做的那一件事。
function Hero({ onPick, needsProject, onOpen, onKeep }: HeroProps) {
  return (
    <div className="hero">
      <RMark />
      <div className="t">{needsProject ? t("先打开一个项目") : t("交待一件事，它自己往下做")}</div>
      <div className="s">
        {needsProject
          ? t("它读代码、跑测试、改文件 —— 都在你选定的那个文件夹里。")
          : t("读代码、联网查证、派子代理、改文件 —— 每一步都同时落进「轨迹」，那是机器记录，不是给人读的叙事。")}
      </div>
      {needsProject ? (
        <div className="herogo">
          <button className="pick" onClick={onOpen}>
            {t("打开项目…")}
          </button>
          <button className="stay" onClick={onKeep}>
            {t("就用当前位置")}
          </button>
        </div>
      ) : (
        <div className="qs">
          {SUGGESTIONS.map((s) => (
            <button className="sug" key={s} onClick={() => onPick(t(s))}>
              {t(s)}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
