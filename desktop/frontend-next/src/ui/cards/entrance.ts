// 卡片入场动画"一生只播一次"的登记表。
//
// 两类 DOM 重建都会让 app.css 的 @keyframes card 随重建重播：流式结束时
// 最后一张卡从 live 渲染位迁入虚拟分块（Transcript 的 live→block 边界），
// 以及虚拟化滚动让离屏卡片重挂载。重建的是同一张卡，重播入场在深色主题
// 下读作整卡黑一下。id 来自 session.ts 的 nextId()——进程内全局自增、
// 永不复用，所以这张表不需要随会话切换清理；页面刷新即自然复位。
const played = new Set<string>();

// 首次见到该 id 返回 true（播入场动画并记录），之后一律 false（静默）。
// 无 id 的卡无法登记，保持现状（每次挂载都播）。
export function entranceFirst(id: string | undefined): boolean {
  if (!id) return true;
  if (played.has(id)) return false;
  played.add(id);
  return true;
}
