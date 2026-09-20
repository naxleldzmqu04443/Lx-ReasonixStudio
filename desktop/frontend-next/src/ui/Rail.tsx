import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { t } from "../i18n";
import { nearestHit, hitLineHeight, highlightSegments } from "./search_geometry";
import { findDebug } from "./find_debug";

export interface RailMark {
  id: string;
  text: string;
  // 该卡内第几处命中（0 起，按 DOM 渲染顺序）：查找导航逐命中走，
  // reveal 据此把第 k 处滚进视野；会话主刻度不带此字段（视同 0）。
  k?: number;
  // Which block holds it and where inside that block, because the block is what
  // survives virtualisation: an unmounted one is a placeholder with the right
  // height, so its position is known even when the message itself has no node.
  // Position in the transcript, counted in entries — see fractionsOf.
  at: number;
  // Which block holds it, for a jump: the block is what exists while the
  // message itself is unmounted.
  block: number;
  within: number;
  of: number;
  files: number;
}

interface Props {
  marks: RailMark[];
  // How many entries the transcript holds, which is what a mark's position is a
  // fraction of.
  total: number;
  scroll: RefObject<HTMLDivElement | null>;
  flow: RefObject<HTMLDivElement | null>;
  onJump: (mark: RailMark) => void;
  // Dragging the box is the reader moving, and the follow has to be told so —
  // the same release a wheel gets.
  onGrab: () => void;
  // Only the transcript on screen answers the keys; a pane on another tab keeps
  // its rail but must not fight for them.
  bound: boolean;
  // 会话内查找（Ctrl+F）：搜索条的开关状态、命中线（逐处命中，同一张卡里
  // 的每一处各一条线、各一次导航）、查询词与回调。点击命中线走 onHitJump
  // —— 落块、settle 到行的机制与主刻度同一条，卡内按 k 精确定位。
  findOpen: boolean;
  query: string;
  hits: RailMark[];
  onQuery: (q: string) => void;
  onFindClose: () => void;
  onHitJump: (mark: RailMark) => void;
}

// Where a mark sits on the rail. Even spacing with a step cap, hanging from
// the top edge: centered, the bundle floats mid-track over conversation text,
// so it starts from a fixed top margin instead. The cap keeps neighbours
// legible — the rail reads as "which of my questions is this", not as a
// stretched ruler.
const RAIL_STEP_MAX = 16;
const RAIL_TOP = 12;
// 底部也留白：刻度束最多伸到距编辑框 RAIL_BOTTOM + 两个间距处，不再贴底。
const RAIL_BOTTOM = 16;

// Pointer events report visual viewport pixels, while rail marks are positioned
// in the element's unscaled CSS pixels. CSS zoom (the interface size setting)
// makes those two rulers diverge, so always project the pointer back into the
// rail's own coordinate space. Reading the actual rendered ratio also covers
// Windows DPI and any future transform instead of trusting a saved zoom value.
function railLocalY(clientY: number, rail: HTMLElement): number {
  const rect = rail.getBoundingClientRect();
  const localHeight = rail.clientHeight || rail.offsetHeight;
  if (rect.height <= 0 || localHeight <= 0) return clientY - rect.top;
  return (clientY - rect.top) * (localHeight / rect.height);
}

// 间距只有这一把尺子：evenTops 排布、aim 的迟滞、山峰推挤、压线判定都
// 从这里取值 —— 各写一份就会各按各的量，显示和点击又开始不一致。
function stepOf(count: number, rail: number): number {
  if (count === 0 || rail <= 0) return RAIL_STEP_MAX;
  return Math.min((rail - RAIL_TOP - RAIL_BOTTOM) / (count + 1), RAIL_STEP_MAX);
}
function evenTops(count: number, rail: number): number[] {
  if (count === 0 || rail <= 0) return [];
  const step = stepOf(count, rail);
  return Array.from({ length: count }, (_, i) => RAIL_TOP + i * step);
}

export function Rail({ marks, total, scroll, flow, onJump, onGrab, bound, findOpen, query, hits, onQuery, onFindClose, onHitJump }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const [tops, setTops] = useState<number[]>([]);
  const [view, setView] = useState({ top: 0, height: 0 });
  const [at, setAt] = useState(-1);
  // 指针此刻在轨道上的 y：hover 山峰以它为中心；离开轨道即收回。
  const [pointer, setPointer] = useState<number | null>(null);
  // 左侧命中轨道自己的指针 y：与主轨道同一套山峰算法，各量各的尺。
  const [lPointer, setLPointer] = useState<number | null>(null);
  // 搜索条与命中点：findOpen 由 Ctrl+F 脉冲打开；hit 是当前命中的下标，
  // Enter 循环跳转与 hover 预览共用它。搜索条挂载后把焦点交给输入框。
  const findBox = useRef<HTMLInputElement>(null);
  // hit 只归键盘导航（Enter/↑↓）与点击所有：换词即归零，回车的起点永远是
  // 第 1 处。hover 只驱动 lHover（预览+山峰），不碰 hit —— 之前两者共用，
  // 鼠标滑过第 6 条后换词，计数就停在 6/1 这种鬼数字上，下一次 Enter 也
  // 从旧位置接着走。
  const [hit, setHit] = useState(-1);
  const [hoverHit, setHoverHit] = useState(-1);
  const [hitTops, setHitTops] = useState<number[]>([]);
  // 预览泡只在鼠标 hover 命中线时弹出（peekOn）；键盘的下一处/上一处只把
  // mark 点亮、滚动正文，不弹泡 —— 弹泡是 hover 的语言，键盘是光标的语言。
  // 淡出也只关泡：mark 的高亮留着，直到 hover 换人或下一次导航换人。
  const [hitOut, setHitOut] = useState(false);
  const [peekOn, setPeekOn] = useState(false);
  const outTimer = useRef<number | null>(null);
  const navRef = useRef<HTMLElement>(null);
  const peekRef = useRef<HTMLDivElement>(null);
  const fadeOut = useCallback(() => {
    setHitOut(true);
    outTimer.current = window.setTimeout(() => {
      outTimer.current = null;
      setPeekOn(false);
      setHitOut(false);
    }, 160);
  }, []);
  const enterHits = useCallback((i: number) => {
    if (outTimer.current !== null) {
      clearTimeout(outTimer.current);
      outTimer.current = null;
    }
    setHitOut(false);
    setHoverHit(i);
    setPeekOn(true);
    const m = hits[i];
    findDebug("find.hover", {
      index: i,
      total: hits.length,
      id: m?.id,
      row: m?.at,
      block: m?.block,
      within: m?.within,
      k: m?.k ?? 0,
      text: m?.text ?? "",
    });
  }, [hits]);
  const navTo = useCallback((source: string, next: number, key?: string) => {
    const m = hits[next];
    if (!m) {
      findDebug("find.navigate_missing", { source, key, index: next, total: hits.length });
      return;
    }
    findDebug("find.navigate", {
      source,
      key,
      index: next,
      total: hits.length,
      id: m.id,
      row: m.at,
      block: m.block,
      within: m.within,
      of: m.of,
      k: m.k ?? 0,
      text: m.text,
    });
    setHit(next);
    setPeekOn(false);
    onHitJump(m);
  }, [hits, onHitJump]);
  useEffect(() => {
    if (!peekOn) return;
    let armed = false;
    let ax = 0;
    let ay = 0;
    const inside = (x: number, y: number) => {
      const nav = navRef.current?.getBoundingClientRect();
      if (nav && x >= nav.left && x <= nav.right && y >= nav.top && y <= nav.bottom) return true;
      const peek = peekRef.current?.getBoundingClientRect();
      if (peek && x >= peek.left && x <= peek.right && y >= peek.top && y <= peek.bottom) return true;
      return false;
    };
    const onMove = (ev: MouseEvent) => {
      if (outTimer.current !== null) return;
      if (inside(ev.clientX, ev.clientY)) {
        armed = false;
        return;
      }
      if (!armed) {
        armed = true;
        ax = ev.clientX;
        ay = ev.clientY;
        return;
      }
      if (Math.hypot(ev.clientX - ax, ev.clientY - ay) > 5) fadeOut();
    };
    addEventListener("mousemove", onMove);
    return () => removeEventListener("mousemove", onMove);
  }, [peekOn, fadeOut]);
  // 换词（含清空）：导航下标、hover 下标、预览全部归零 —— 旧下标对着新
  // 结果集没有意义，6/1、20/24 都是它漏下的残影。清定时器防换词瞬间旧
  // 泡闪一下。
  useEffect(() => {
    findDebug("find.query_state", { open: findOpen, query, total: hits.length, previousHit: hit });
    setHit(-1);
    setHoverHit(-1);
    setPeekOn(false);
    setHitOut(false);
    if (outTimer.current !== null) {
      clearTimeout(outTimer.current);
      outTimer.current = null;
    }
  }, [query]);
  useEffect(() => {
    if (findOpen) requestAnimationFrame(() => findBox.current?.focus());
  }, [findOpen]);
  // 搜索开启时，焦点不在输入控件里（点过正文或命中线之后）也接 ↑↓/Enter：
  // 否则"按了没反应"成了唯一反馈，导航像被跳过。焦点在输入框/编辑区时让位
  // 给它们自己的键盘处理，避免双触发。
  useEffect(() => {
    if (!findOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Enter" && e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
      const active = document.activeElement as HTMLElement | null;
      if (active && (active.tagName === "INPUT" || active.tagName === "TEXTAREA" || active.isContentEditable)) return;
      if (hits.length === 0) return;
      e.preventDefault();
      const back = e.shiftKey || e.key === "ArrowUp";
      const next = back
        ? (hit <= 0 ? hits.length - 1 : hit - 1)
        : (hit < 0 ? 0 : (hit + 1) % hits.length);
      navTo("document-key", next, e.key);
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [findOpen, hits, hit, navTo]);
  // Which mark the keys last walked to. Kept apart from `at`, which the pointer
  // owns: hovering somewhere else must not move where the keys resume from.
  const here = useRef(-1);
  // 点击跳转后钉住被点的那条线：aim 不再改 at，鼠标怎么动黄条都不跳，
  // 直到指针离开轨道（或点另一条线换目标）。见 aim / jump。
  const pinned = useRef(false);
  // 点击锚点：pointerdown（先于 mousedown 引发的 blur/focus 焦点链）记下
  // "按下那一瞬显示的条"，click 只跳它 —— 焦点链在中间怎么折腾都改不了
  // 跳转目标。jump 后清零，键盘 Enter（无 pointerdown）回落到 at。
  const clickAnchor = useRef(-1);
  // Content height and rail height, read when they change rather than per
  // frame: a follow writes scrollTop every frame and must not pay a layout for
  // this on the way.
  const geom = useRef({ content: 1, rail: 1 });

  const measure = useCallback(() => {
    const root = scroll.current;
    const inner = flow.current;
    const box = host.current;
    if (!root || !inner || !box) return;
    const rail = root.clientHeight;
    box.style.setProperty("--rail-h", rail + "px");
    geom.current = { content: root.scrollHeight || 1, rail };
    setTops(evenTops(marks.length, rail));
    setHitTops(evenTops(hits.length, rail));
    setView({
      top: (root.scrollTop / (root.scrollHeight || 1)) * rail,
      height: Math.max(16, (root.clientHeight / (root.scrollHeight || 1)) * rail),
    });
  }, [marks, hits, total, scroll, flow]);

  useLayoutEffect(measure, [measure]);

  useEffect(() => {
    const root = scroll.current;
    const inner = flow.current;
    if (!root || !inner) return;
    // Scrolling only moves the viewport box, and that needs no measurement —
    // the two heights it divides by were captured when they last changed.
    const onScroll = () => {
      const { content, rail } = geom.current;
      setView((v) => ({ ...v, top: (root.scrollTop / content) * rail }));
    };
    root.addEventListener("scroll", onScroll, { passive: true });
    const ro = new ResizeObserver(measure);
    ro.observe(inner);
    ro.observe(root);
    return () => {
      root.removeEventListener("scroll", onScroll);
      ro.disconnect();
    };
  }, [scroll, flow, measure]);

  // ⌘↑ / ⌘↓ walk the marks. Which one you are "at" is decided by the viewport,
  // not by a cursor the rail would have to keep: the nearest mark above the top
  // of the view is where you are, so the keys agree with what you can see.
  useEffect(() => {
    if (!bound) return;
    const onKey = (e: KeyboardEvent) => {
      if (!e.metaKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
      const el = e.target as HTMLElement | null;
      if (el && (el.tagName === "TEXTAREA" || el.tagName === "INPUT" || el.isContentEditable)) return;
      const root = scroll.current;
      if (!root || tops.length === 0) return;
      const up = e.key === "ArrowUp";
      // Walk the marks themselves. Comparing the viewport's pixel position
      // against mark positions would mix two rulers — the marks are placed by
      // entry count now, precisely so that mounting cannot move them.
      let pick: number;
      if (here.current >= 0) {
        pick = here.current + (up ? -1 : 1);
      } else {
        // Nothing walked yet: start from whichever mark the viewport is nearest,
        // which is the one fraction of the transcript it is showing.
        const seen = Math.min(1, root.scrollTop / Math.max(1, root.scrollHeight - root.clientHeight));
        const near = tops.reduce((best, y, i) => (Math.abs(y / Math.max(1, geom.current.rail) - seen) < Math.abs(tops[best] / Math.max(1, geom.current.rail) - seen) ? i : best), 0);
        pick = up ? near : Math.min(near + 1, tops.length - 1);
      }
      if (pick < 0 || pick >= marks.length) return;
      here.current = pick;
      e.preventDefault();
      onJump(marks[pick]);
      setAt(pick);
      setTimeout(() => setAt((v) => (v === pick ? -1 : v)), 1400);
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [bound, tops, marks, scroll, onJump]);

  // The pointer's y decides which mark it means. Hitting a three-pixel line is
  // not a thing anyone should have to do, and a mark that moved under the
  // pointer to acknowledge the hover would take itself out from under it.
  const aim = (y: number) => {
    if (pinned.current) {
      // 钉住期间山峰继续跟指针，但换选不在这里做：点击跳转引发的滚动与
      // 虚拟块重挂会让浏览器补发合成 mousemove，y 被布局抖动污染 —— 用它
      // 压线换选，高亮就在点击后自己漂到邻居（鼠标明明没动）。换选只认
      // 物理进出，见下方 onMouseEnter。
      setPointer(y);
      return;
    }
    let best = -1;
    let dist = Infinity;
    tops.forEach((top, i) => {
      const d = Math.abs(top - y);
      if (d < dist) {
        dist = d;
        best = i;
      }
    });
    // 换线迟滞：间距缩小后命中框比间距还宽，最近线在指针过半间距时就换人，
    // 黄条来回跳 —— 已点亮的线要等指针离开它超过 3/4 个间距才让位。
    if (at >= 0 && best !== at) {
      const keep = Math.abs((tops[at] ?? 0) - y);
      const step = stepOf(marks.length, geom.current.rail);
      if (keep <= step * 0.75) best = at;
    }
    setAt(dist <= 60 ? best : -1);
    setPointer(y);
  };

  // 点击跳转：钉住被点的那条线，高亮从此不随指针漂移；
  // 鼠标离开轨道才解除（见 onMouseLeave）。
  const jump = (mark: RailMark, i: number) => {
    pinned.current = true;
    setAt(i);
    clickAnchor.current = -1;
    onJump(mark);
  };

  // Dragging the viewport box scrolls, because it is now the only scroll
  // indicator this transcript has — the native bar is hidden, two things saying
  // "you are here" side by side being the thing that made it look doubled.
  const drag = (e: React.PointerEvent) => {
    const root = scroll.current;
    const nav = e.currentTarget.parentElement;
    if (!root || !nav) return;
    e.preventDefault();
    e.stopPropagation();
    onGrab();
    const from = railLocalY(e.clientY, nav);
    const start = root.scrollTop;
    const { rail } = geom.current;
    // What can be dragged is the track minus the box; what it covers is the
    // content minus one screen. Using rail-over-content instead makes every
    // drag fall behind the pointer by exactly the ratio of those two.
    //
    // Both are read per move, not captured on grab: blocks mount as the drag
    // travels and the content grows under it, which otherwise leaves the box
    // a few percent ahead of the pointer by the end. A drag is a handful of
    // events, so the layout it costs is nothing next to a streaming frame.
    const move = (ev: PointerEvent) => {
      const content = root.scrollHeight || 1;
      const box = Math.max(16, (root.clientHeight / content) * rail);
      const track = Math.max(1, rail - box);
      const pointer = railLocalY(ev.clientY, nav);
      root.scrollTop = start + ((pointer - from) / track) * Math.max(0, content - root.clientHeight);
    };
    const up = () => {
      removeEventListener("pointermove", move);
      removeEventListener("pointerup", up);
    };
    addEventListener("pointermove", move);
    addEventListener("pointerup", up);
  };

  if (marks.length === 0 && hits.length === 0 && !findOpen) return null;
  const shown = at >= 0 ? marks[at] : null;
  // 泡只认 hover（peekOn）；键盘导航点亮 mark 但不弹泡。
  const hitShown = peekOn && hoverHit >= 0 ? hits[hoverHit] : null;

  return (
    <div className="railhost" ref={host} aria-hidden={undefined}>
      <nav
        className="srail"
        aria-label={t("你说过的话")}
        onMouseMove={(e) => aim(railLocalY(e.clientY, e.currentTarget))}
        onMouseLeave={() => { pinned.current = false; setAt(-1); setPointer(null); }}
        onPointerDown={() => { clickAnchor.current = at; }}
        onClick={(e) => {
          // 点击（线条/空白/键盘 Enter）一律跳"按下那一瞬显示的那条"：所见
          // 即所跳，右侧黄条与预览原地不动，只有左侧内容区滚动定位。鼠标
          // 点击（detail>=1）用 pointerdown 记下的锚点，早于焦点链；键盘
          // Enter（detail=0，无 pointerdown）回落到此刻的 at。
          const target = e.detail >= 1 && clickAnchor.current >= 0 ? clickAnchor.current : at;
          if (target >= 0) jump(marks[target], target);
        }}
      >
        <i className="srail-view" style={{ top: view.top, height: view.height }} onPointerDown={drag} />
        {marks.map((m, i) => {
          const base = tops[i] ?? 0;
          // 山峰：hover 时以指针为中心，附近的线被从指针处向外推开、拉长。
          // 推的只是线 —— 命中框不动，aim 仍按原始位置命中，否则目标会
          // 从指针底下跑掉。半径与推距随刻度间距收缩，推距封顶在间距的
          // 四成：亮线 7px 加邻居 4px，推距再大就贴成重叠。
          // 点亮的那条不再位移，稳稳停在指针旁。
          const gap = stepOf(marks.length, geom.current.rail);
          const sigma = Math.max(24, gap * 1.4);
          const d = pointer == null ? 0 : base - pointer;
          const bell = pointer == null ? 0 : Math.exp(-(d * d) / (2 * sigma * sigma));
          const lit = i === at;
          const lift = lit ? 0 : Math.sign(d) * Math.min(12, gap * 0.4) * bell;
          const sx = lit ? 2.1 : 1 + 0.6 * bell;
          // 默认 0.3 半透明；靠近指针的随贴近度渐实，点亮的恒为 1。
          const op = lit ? 1 : 0.3 + 0.7 * bell;
          // 跳转统一由 nav 的 onClick 处理（所见即所跳）；focus 只在键盘
          // 导航（无 hover 显示）时参与点亮 —— 鼠标点击落框瞬间若抢先
          // setAt，会把显示改到命中框重叠区的另一条上。
          // 钉住时的换选只认物理进出：enter 别的命中框才算明确换选 ——
          // 滚动补发的合成 mousemove 没有对应的 enter，动不了高亮。
          return (
            <button
              key={m.id}
              className="srail-m"
              style={{ top: base }}
              data-on={lit ? "" : undefined}
              aria-label={m.text.slice(0, 40)}
              onMouseEnter={() => {
                if (pinned.current && i !== at) {
                  pinned.current = false;
                  setAt(i);
                }
              }}
              onFocus={() => {
                // 只在键盘导航（无 hover 显示、指针不在轨道）时点亮：鼠标
                // 点击链 mousedown→blur→focus 会先把 at 清成 -1 再进这里，
                // 若此时点亮，显示就被抢到命中框按钮上，点击随即跳错。
                if (at < 0 && pointer == null) setAt(i);
              }}
              onBlur={() => {
                // 指针还在轨道上时 blur 不清显示 —— 显示归 hover 管：点击
                // 别的按钮引发的焦点转移若清了 at，紧随的 focus 与 click 就
                // 都拿不到"按下那一瞬的显示"了。真正的离开走 onMouseLeave。
                if (pointer == null) setAt(-1);
              }}
            >
              {/* 会动的是这条线，按钮本身不动 —— 它一动就会从指针底下跑掉 */}
              <i
                style={{
                  height: lit ? 7 : 4,
                  width: 16,
                  opacity: op,
                  transform: `translateY(${lift.toFixed(2)}px) scaleX(${sx.toFixed(3)})`,
                }}
              />
            </button>
          );
        })}
      </nav>
      {/* 会话内查找：搜索条（Ctrl+F 打开）与命中轨道。命中轨道贴在转录左缘，
          一行一条蓝色横线，与右侧灰色的"你说过的话"刻度分居两侧；hover 出
          上下文预览，点击滚动定位到那一行，Enter/Shift+Enter 沿命中循环。
          命中层不挡会话内容 —— 只有横线按钮本身接指针。 */}
      {findOpen && (
        <div className="srail-find" role="search">
          {/* 框内左侧的放大镜：点它就是把焦点还给输入框 —— railhost 不吃指针，
              之前搜索框自己也没开 pointer-events，点过别处后它就再也点不活了。 */}
          <button
            type="button"
            className="mag"
            tabIndex={-1}
            aria-label={t("查找")}
            title={t("会话内查找　Ctrl+F")}
            onClick={(e) => { e.preventDefault(); findBox.current?.focus(); }}
          >
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <circle cx="7" cy="7" r="3.8" />
              <path d="M10.1 10.1 13.4 13.4" />
            </svg>
          </button>
          <input
            ref={findBox}
            type="search"
            value={query}
            placeholder={t("在这段对话里查找")}
            aria-label={t("在这段对话里查找")}
            onChange={(e) => onQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === "ArrowDown" || e.key === "ArrowUp") {
                // Enter/↓ 到下一处，Shift+Enter/↑ 到上一处：上下键不移动光标，
                // 它的职责是沿命中走，与点击/hover 共用同一个 hit 下标。
                e.preventDefault();
                if (hits.length === 0) return;
                const back = e.shiftKey || e.key === "ArrowUp";
                const next = back
                  ? (hit <= 0 ? hits.length - 1 : hit - 1)
                  : (hit < 0 ? 0 : (hit + 1) % hits.length);
                navTo("input-key", next, e.key);
              } else if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                onQuery("");
                onFindClose();
              }
            }}
          />
          <span className="n" aria-live="polite">
            {query.trim() ? (hits.length > 0 ? `${((peekOn && hoverHit >= 0 ? hoverHit : hit < 0 ? 0 : hit)) + 1} / ${hits.length}` : t("无结果")) : ""}
          </span>
          <button className="x" aria-label={t("关闭查找")} onClick={() => { onQuery(""); onFindClose(); }}>×</button>
        </div>
      )}
      {hitTops.length > 0 && (
        <nav
          ref={navRef}
          className="lrail"
          aria-label={t("查找命中")}
          onMouseMove={(e) => {
            const y = railLocalY(e.clientY, e.currentTarget);
            setLPointer(y);
            const i = nearestHit(hitTops, y);
            if (i >= 0) enterHits(i);
          }}
          onMouseLeave={() => setLPointer(null)}
          onClick={(e) => {
            if (e.detail === 0) return;
            const i = nearestHit(hitTops, railLocalY(e.clientY, e.currentTarget));
            if (i >= 0) navTo("rail-click", i);
          }}
          onMouseEnter={() => {
            // 回到命中线带就中断淡出：泡可能还在 .out 的过渡里，拉回来。
            if (outTimer.current !== null) {
              clearTimeout(outTimer.current);
              outTimer.current = null;
              setHitOut(false);
            }
          }}
        >
          {hits.map((m, i) => {
            const base = hitTops[i] ?? 0;
            // 与右侧主刻度同一套山峰：默认 0.3 半透明，靠近指针渐实，选中的恒为 1。
            const gap = stepOf(hits.length, geom.current.rail);
            const sigma = Math.max(24, gap * 1.4);
            const d = lPointer == null ? 0 : base - lPointer;
            const bell = lPointer == null ? 0 : Math.exp(-(d * d) / (2 * sigma * sigma));
            // 点亮认两个下标：hit 归键盘/点击，hoverHit 归鼠标滑过 —— 各来
            // 各的，互不挤掉对方的亮。
            const lit = i === hit || (lPointer !== null && i === hoverHit);
            // Centers stay fixed: hover only changes width and opacity.
            const lift = 0;
            const sx = lit ? 2.1 : 1 + 0.6 * bell;
            const op = lit ? 1 : 0.3 + 0.7 * bell;
            // Subpixel heights keep the line inside its slot at high density.
            const lineH = hitLineHeight(gap, lit);
            return (
              <button
                key={`hit-${m.id}-${i}`}
                className="lrail-h"
                style={{ top: base }}
                data-on={lit ? "" : undefined}
                aria-label={m.text.slice(0, 40)}
                onClick={(e) => {
                  // Pointer clicks bubble to the coordinate-based nav handler.
                  // Keyboard activation still selects the focused button.
                  if (e.detail !== 0) return;
                  e.stopPropagation();
                  navTo("rail-button-key", i);
                }}
              >
                {/* 会动的是这条线，按钮本身不动 —— 它一动就会从指针底下跑掉 */}
                <i
                  style={{
                    height: lineH,
                    width: 16,
                    opacity: op,
                    boxShadow: gap < 8 ? "none" : undefined,
                    transform: `translateY(${lift.toFixed(2)}px) scaleX(${sx.toFixed(3)})`,
                  }}
                />
              </button>
            );
          })}
        </nav>
      )}
      {hitShown && (
        <div
          ref={peekRef}
          className={`srail-peek hit${hitOut ? " out" : ""}`}
          style={{ top: Math.min(Math.max(hitTops[hoverHit] ?? 0, 44), Math.max(44, geom.current.rail - 44)) }}
          role="tooltip"
        >
          <div className="hd">
            <span className="n">{t("第 {n} 处", { n: hoverHit + 1 })}</span>
          </div>
          <div className="tx">
            {highlightSegments(hitShown.text, query).map((s, j) =>
              s.hit ? <b key={j} data-hl="">{s.text}</b> : <span key={j}>{s.text}</span>,
            )}
          </div>
        </div>
      )}
      {/* 贴着轨道两端的那几条，预览要收进容器里 —— 否则它会被裁掉一半 */}
      {shown && (
        <div
          className="srail-peek"
          style={{ top: Math.min(Math.max(tops[at] ?? 0, 44), Math.max(44, geom.current.rail - 44)) }}
          role="tooltip"
        >
          <div className="hd">
            <span className="n">{t("第 {n} 句", { n: at + 1 })}</span>
            {shown.files > 0 && <span>{t("{n} 个文件", { n: shown.files })}</span>}
          </div>
          <div className="tx">{shown.text}</div>
        </div>
      )}
    </div>
  );
}
