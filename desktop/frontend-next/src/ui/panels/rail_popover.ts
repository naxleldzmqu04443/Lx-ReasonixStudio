const POPOVER_WIDTH = 310;
const EDGE = 8;
const GAP = 10;

export interface RailPopoverPosition {
  left: number;
  top: number;
  place: "left" | "right";
}

export function railPopoverPosition(
  rect: Pick<DOMRect, "left" | "right" | "top">,
  estimatedHeight: number,
  viewport = { width: window.innerWidth, height: window.innerHeight },
  interfaceZoom = Number.parseFloat(getComputedStyle(document.documentElement).zoom) || 1,
): RailPopoverPosition {
  const zoom = Number.isFinite(interfaceZoom) && interfaceZoom > 0 ? interfaceZoom : 1;
  const leftEdge = rect.left / zoom;
  const rightEdge = rect.right / zoom;
  const viewWidth = viewport.width / zoom;
  const viewHeight = viewport.height / zoom;
  const fitsLeft = leftEdge >= POPOVER_WIDTH + GAP + EDGE;
  return {
    left: fitsLeft ? leftEdge - POPOVER_WIDTH - GAP : Math.max(EDGE, Math.min(rightEdge + GAP, viewWidth - POPOVER_WIDTH - EDGE)),
    top: Math.max(EDGE, Math.min(rect.top / zoom - GAP, viewHeight - estimatedHeight - EDGE)),
    place: fitsLeft ? "left" : "right",
  };
}
