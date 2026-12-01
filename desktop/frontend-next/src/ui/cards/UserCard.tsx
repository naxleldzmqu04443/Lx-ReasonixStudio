import { useEffect, useState } from "react";
import type { Checkpoint, RewindPlan, RewindResult, RewindScope } from "../../port/port";
import type { Item } from "../../state/session";
import { RewindControl } from "./RewindControl";
import { t } from "../../i18n";
import { ImageThumbnail, imageAttachmentRefs } from "../ImagePreview";
import { entranceFirst } from "./entrance";

// 今天显示 HH:mm；昨天及更早显示 yyyy-MM-dd HH:mm。判定按当下动态计算。
function messageClock(at: number): string {
  const d = new Date(at);
  const hhmm = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
  const now = new Date();
  if (at >= new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()) return hhmm;
  const ymd = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  return `${ymd} ${hhmm}`;
}

// 过 0 点后今天/昨天会翻转：排一个到下个 0 点的定时器触发一次重渲染，
// 让屏幕上已有的旧卡片重新格式化，不需要手动刷新。
function useDayRoll(): void {
  const [, setTick] = useState(0);
  useEffect(() => {
    const now = new Date();
    const next = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1).getTime();
    const timer = setTimeout(() => setTick((n) => n + 1), Math.max(next - Date.now(), 1000));
    return () => clearTimeout(timer);
  });
}

export function UserCard({
  item,
  cp,
  timestampsEnabled,
  onPrepareRewind,
  onCommitRewind,
  onUndoRewind,
}: {
  item: Extract<Item, { t: "user" }>;
  cp?: Checkpoint;
  timestampsEnabled?: boolean;
  onPrepareRewind?: (turn: number, scope: RewindScope) => Promise<RewindPlan>;
  onCommitRewind?: (planId: string) => Promise<RewindResult>;
  onUndoRewind?: (transactionId: string) => Promise<void>;
}) {
  // 入场动画一生只播一次：重挂载不再重播（否则深色主题下黑一下）。
  const [entrance] = useState(() => entranceFirst(item.id));
  useDayRoll();
  const images = imageAttachmentRefs(item.text);
  const markers = [...item.text.matchAll(/\[(?:user_image|referenced_image)\b([^\]]*)\]/g)].map((m) => m[1]);
  const imageNames = markers.map((marker) => marker.match(/\bname="([^"]*)"/)?.[1]);
  // A quote of a quote continues to point at the selected original occurrence.
  const imageIndexes = markers.map((marker) => Number(marker.match(/\bref_index="(\d+)"/)?.[1] || marker.match(/\bimg_index="(\d+)"/)?.[1] || 0));
  const displayText = item.text.replace(/\s*\[(?:user_image|referenced_image)\b[^\]]*\]/g, "").trim();
  return (
    // data-item is the rail's anchor: it jumps by block first, then finds the
    // message itself once that block has mounted.
    <div className="call" data-entrance={entrance ? undefined : "off"} data-k="me" data-item={item.id} data-pending={item.pending ? "" : undefined}>
      <div className="g">
        <span className="sym">{t("你")}</span>
        <span className="line" />
      </div>
      <div className="c">
        <div className="hl">
          <span className="nm">{t("我")}</span>
          {timestampsEnabled && item.at != null && <span className="ts">{messageClock(item.at)}</span>}
          {item.pending && <span className="pend">{t("插话排队中 · 当前响应结束后优先送达")}</span>}
          {/* The entry point lives on the turn it returns to, so there is no
              list to read and no turn number to match up by eye. */}
          {cp && onPrepareRewind && onCommitRewind && onUndoRewind && (
            <RewindControl cp={cp} onPrepare={onPrepareRewind} onCommit={onCommitRewind} onUndo={onUndoRewind} />
          )}
        </div>
        <div className="out">
          <div className="txt" data-search-body>{displayText}</div>
          {images.length > 0 && <div className="image-thumbs">{images.map((path, index) => <ImageThumbnail key={path} path={path} name={imageNames[index]} imageIndex={imageIndexes[index]} occurrenceKey={`${item.id}:${path}`} />)}</div>}
        </div>
      </div>
    </div>
  );
}
