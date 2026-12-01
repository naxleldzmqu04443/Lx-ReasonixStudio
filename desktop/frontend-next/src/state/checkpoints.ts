import type { Checkpoint } from "../port/port";
import type { Item } from "./session";

// Restored user cards carry the exact kernel turn from /history. A newly sent
// card predates that round trip, so it temporarily falls back to the ordered,
// prompt-confirmed pairing used by the live transcript.
//
// A rewind is destructive and cannot itself be undone. So a row that does not
// match gets no entry point at all: showing one against the wrong turn would
// throw away work the user never asked to lose.
export function pairCheckpoints(items: Item[], checkpoints: Checkpoint[]): Map<string, Checkpoint> {
  const pairs = new Map<string, Checkpoint>();
  const users = items.filter((i): i is Extract<Item, { t: "user" }> => i.t === "user");
  const byTurn = new Map(checkpoints.map((cp) => [cp.turn, cp]));
  const used = new Set<number>();
  let at = 0;
  for (const user of users) {
    // A queued steer is not a turn of its own yet, so it consumes no checkpoint.
    if (user.pending) continue;
    if (user.checkpointTurn !== undefined) {
      const exact = byTurn.get(user.checkpointTurn);
      if (exact) {
        pairs.set(user.id, exact);
        used.add(exact.turn);
      }
      continue;
    }
    while (at < checkpoints.length && used.has(checkpoints[at].turn)) at++;
    const cp = checkpoints[at];
    if (!cp) break;
    at++;
    if (cp.prompt.trim() === user.text.trim()) {
      pairs.set(user.id, cp);
      used.add(cp.turn);
    }
  }
  return pairs;
}
