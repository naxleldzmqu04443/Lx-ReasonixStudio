const BOTTOM_MARGIN = 48;

export function shouldFollowTranscript(pinned: boolean, running: boolean): boolean {
  return pinned && running;
}

interface ReleaseCheck {
  movingUp: boolean;
  selfScrolling: boolean;
  pinned: boolean;
  quiet: boolean;
  distanceFromBottom: number;
  running: boolean;
  recentGesture: boolean;
}

// During a live turn, layout can move scrollTop while a tool card grows or a
// virtual block is replaced by its measured height. That movement is not the
// reader leaving the bottom. A live turn therefore needs an input gesture as
// evidence; while idle, the positional fallback still covers browser find and
// assistive navigation, which do not necessarily emit wheel/key events.
export function shouldReleaseTranscriptFollow(check: ReleaseCheck): boolean {
  if (!check.movingUp || check.selfScrolling || !check.pinned || check.quiet) return false;
  if (check.distanceFromBottom <= BOTTOM_MARGIN) return false;
  if (check.running && !check.recentGesture) return false;
  return true;
}
