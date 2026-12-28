// Web agents that connect while "Add a device or an agent" is open.
import type { WebAgent } from "../api/types";

/** who came since the page opened; before is the ids that were there, null until they are known */
export const cameSince = (before: string[] | null, now: WebAgent[] | undefined): WebAgent[] =>
  before && now ? now.filter((a) => !before.includes(a.id)) : [];

/** "Claude is connected.", "Claude and ChatGPT are connected.", "3 agents are connected."; "" for nobody */
export function cameWords(came: WebAgent[]): string {
  const [a, b] = came.map((x) => x.name);
  if (came.length < 2) return a ? `${a} is connected.` : "";
  return came.length === 2 && a !== b ? `${a} and ${b} are connected.` : `${came.length} agents are connected.`;
}
