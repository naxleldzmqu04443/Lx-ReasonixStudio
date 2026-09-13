export const composerMaxHeight = (viewportHeight: number): number => Math.max(0, Math.floor(viewportHeight * 0.5));

export function clampComposerHeight(height: number, naturalHeight: number, viewportHeight: number): number {
  const ceiling = composerMaxHeight(viewportHeight);
  const floor = Math.min(Math.max(0, naturalHeight), ceiling);
  return Math.min(ceiling, Math.max(floor, Math.round(height)));
}
