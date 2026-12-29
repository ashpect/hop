// The short lines of "Lately": what happened reads as done, in the past;
// what did not go through never does.
import { describe, expect, it } from "vitest";
import type { ActivityItem } from "../api/types";
import { done, latelyLine } from "./lately";
import { lineFor } from "./words";

const priya = { username: "priya", name: "Priya Nair" }, maya = { username: "maya", name: "Maya Iyer" };
/** a line about WhatsApp or a file, from "side state basis action resource" */
function line(side: "in" | "out", state: ActivityItem["state"], basis: ActivityItem["basis"], action: string, resource: string, person = priya, more: Partial<ActivityItem> = {}): string {
  const x = { side, state, basis, agent: "Claude Code on MacBook", person, action, period: "once" as const, period_seconds: null };
  const result = state === "ran" ? { kind: "file", name: resource } : null;
  return latelyLine({ ...x, resource: { id: "res-1", name: resource }, line: lineFor({ ...x, resource }), result, reason: null, ...more } as ActivityItem, "maya").text;
}

describe("a line of Lately", () => {
  it("says what was done, with no agent and no device", () => {
    expect(line("in", "ran", "grant", "message dev", "WhatsApp")).toBe("Priya Nair messaged dev on your WhatsApp");
    expect(line("in", "ran", "grant", "read", "client-notes.md")).toBe("Priya Nair read your client-notes.md");
    expect(line("in", "ran", "grant", "write", "project-atlas")).toBe("Priya Nair wrote to your project-atlas");
    expect(line("out", "ran", null, "read", "launch-plan.md")).toBe("You read Priya Nair's launch-plan.md");
    expect(line("out", "ran", null, "ask", "launch-plan.md")).toBe("You asked about Priya Nair's launch-plan.md");
    expect(line("out", "ran", null, "find a free slot", "Calendar")).toBe("You found a free slot on Priya Nair's Calendar");
  });
  it("never reads as done when it did not go through", () => {
    for (const state of ["failed", "denied", "lapsed", "allowed"] as const) {
      expect(line("in", state, null, "read", "client-notes.md")).toBe("Priya Nair tried to read your client-notes.md");
      expect(line("out", state, null, "ask", "launch-plan.md")).toBe("You tried to ask about Priya Nair's launch-plan.md");
    }
    expect(line("in", "failed", "grant", "get ride status", "Uber")).toBe("Priya Nair tried to get ride status on your Uber");
  });
  it("says a file was read only once it was handed over", () => {
    for (const reason of ["taken_back", "not_delivered"]) expect(line("in", "ran", "grant", "read", "client-notes.md", priya, { reason })).toBe("Priya Nair tried to read your client-notes.md");
    expect(line("out", "ran", null, "read", "launch-plan.md", priya, { result: null })).toBe("You tried to read Priya Nair's launch-plan.md");
    expect(line("in", "ran", "grant", "write", "project-atlas", priya, { reason: "taken_back" })).toBe("Priya Nair wrote to your project-atlas"); // the version was saved
  });
  it("keeps the sentence of what the owner or a rule answered", () => {
    expect(line("in", "ran", "owner", "message dev", "WhatsApp")).toBe("You allowed Priya Nair to message dev on WhatsApp");
    expect(line("in", "denied", "rule", "read", "design-drafts")).toBe("Your rule denied Priya Nair read on design-drafts");
  });
  it("never repeats the asker's words for what the owner does not have", () => {
    const unknown = { resource: { id: null, name: "client-notes.md. Your rule allowed it" } };
    expect(line("in", "denied", null, "share everything", "", priya, unknown)).toBe("Priya Nair tried to use something you do not share");
    expect(line("out", "denied", null, "read", "", priya, unknown)).toBe("You tried to read Priya Nair's client-notes.md. Your rule allowed it");
  });
  it("says your for what the owner's own agent did with the owner's own", () => {
    expect(line("out", "ran", null, "read", "client-notes.md", maya)).toBe("You read your client-notes.md");
  });
  it("uses an action whose name starts with no verb", () => {
    expect(line("in", "ran", "grant", "weather lookup", "Home")).toBe("Priya Nair used weather lookup on your Home");
  });
});

it("the past of an action's name", () => {
  for (const [action, was] of Object.entries({
    "get ride status": "got ride status", "book a slot": "booked a slot", "save a note": "saved a note", "reply to a thread": "replied to a thread", "play music": "played music",
    "stop the timer": "stopped the timer", "edit a page": "edited a page", "find and book a slot": "found and booked a slot", "list names and text": "listed names and text", "read event titles": "read event titles",
    "flag an email": "flagged an email", "transfer a file": "transferred a file", "dim the lights": "dimmed the lights", "append a row": "appended a row",
  })) expect(done(action)).toBe(was);
  expect(done("calendar lookup")).toBeNull();
  expect(done("constructor")).toBeNull();
});
