// Web agents: who connects while "Add a device or an agent" is open, and what
// the page /allow says when it has no question to ask.
import { ApiError, errorText } from "../api/http";
import type { WebAgent } from "../api/types";

// an agent disconnected and connected again keeps its id: since when is what is new
const key = (a: WebAgent) => a.id + a.created_at;

/** who was there when the page opened, null until it is known: the first list
    read since (fresh), never one kept from another page */
export const thereBefore = (was: string[] | null, fresh: boolean, now: WebAgent[] | undefined): string[] | null =>
  was ?? (fresh && now ? now.map(key) : null);

/** who came since the page opened */
export const cameSince = (before: string[] | null, now: WebAgent[] | undefined): WebAgent[] =>
  before && now ? now.filter((a) => !before.includes(key(a))) : [];

/** "Claude is connected.", "Claude and ChatGPT are connected.", "3 agents are connected."; "" for nobody */
export function cameWords(came: WebAgent[]): string {
  const [a, b] = came.map((x) => x.name);
  if (came.length < 2) return a ? `${a} is connected.` : "";
  return came.length === 2 && a !== b ? `${a} and ${b} are connected.` : `${came.length} agents are connected.`;
}

type Read = { data?: unknown; error: unknown };
const over = (e: unknown) => e instanceof ApiError && (e.status === 404 || e.status === 410);

/** on /allow, in place of the question: the request has ended, by its own read
    or by the answer to Allow or Deny (answered), or a read failed. Null for the
    question, which a read that fails later leaves as it is */
export function noQuestion(id: string, request: Read, me: Read, answered: unknown): { title: string; line: string } | null {
  if (!id || over(request.error) || over(answered)) return { title: "This request has ended.", line: "Go back to your agent and connect again." };
  const failed = (!request.data && request.error) || (!me.data && me.error);
  return failed ? { title: "That did not work.", line: errorText(failed) } : null;
}
