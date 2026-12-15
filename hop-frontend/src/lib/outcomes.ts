// outcomes.ts — hop statuses in human words (the design's vocabulary: never
// raw state words in the UI). Color pairs with a word, never alone.
import type { HopView } from "../types";

export interface Outcome {
  text: string;
  /** css color for the outcome text */
  color: string;
}

const GREEN = "#2E5C3E";
const AMBER = "#7E5A10";
const RED = "#A33D2E";
const BODY = "#55493A";

export function outcome(h: HopView): Outcome {
  const sent = h.direction === "sent";
  switch (h.status) {
    case "responded":
      return { text: "answered", color: GREEN };
    case "pending_approval":
      if (h.approved)
        return sent
          ? { text: "they approved it · ask again", color: GREEN }
          : { text: "you approved it", color: GREEN };
      return sent
        ? { text: "waiting for their approval", color: AMBER }
        : { text: "waiting on you", color: AMBER };
    case "denied":
      // refused by your rule or by you: the row's own sentence says so (RefusedLine)
      return h.denied_by ? { text: "", color: RED } : { text: "✗ blocked", color: RED };
    case "declined":
      return sent
        ? { text: "they declined it", color: BODY }
        : { text: "you declined it", color: BODY };
    case "invalid":
      return { text: "couldn't be understood · nothing was shared", color: BODY };
    case "failed":
      // a request fails for more than one cause: the opened row in Activity says which
      return { text: "didn't go through", color: BODY };
    case "received":
    case "dispatched":
      return { text: "in flight…", color: AMBER };
    default:
      return { text: String(h.status).replace(/_/g, " "), color: BODY };
  }
}
