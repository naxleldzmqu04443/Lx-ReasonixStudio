import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { t } from "../i18n";

export interface RailMark {
  id: string;
  text: string;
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

export function Rail({ marks, total, scroll, flow, onJump, onGrab, bound }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const [tops, setTops] = useState<number[]>([]);
  const [view, setView] = useState({ top: 0, height: 0 });
  const [at, setAt] = useState(-1);
  // 指针此刻在轨道上的 y：hover 山峰以它为中心；离开轨道即收回。
  const [pointer, setPointer] = useState<number | null>(null);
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
    setView({
      top: (root.scrollTop / (root.scrollHeight || 1)) * rail,
      height: Math.max(16, (root.clientHeight / (root.scrollHeight || 1)) * rail),
    });
  }, [marks, total, scroll, flow]);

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
    const from = e.clientY;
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
      root.scrollTop = start + ((ev.clientY - from) / track) * Math.max(0, content - root.clientHeight);
    };
    const up = () => {
      removeEventListener("pointermove", move);
      removeEventListener("pointerup", up);
    };
    addEventListener("pointermove", move);
    addEventListener("pointerup", up);
  };

  if (marks.length === 0) return null;
  const shown = at >= 0 ? marks[at] : null;

  return (
    <div className="railhost" ref={host} aria-hidden={undefined}>
      <nav
        className="srail"
        aria-label={t("你说过的话")}
        onMouseMove={(e) => aim(e.clientY - e.currentTarget.getBoundingClientRect().top)}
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
