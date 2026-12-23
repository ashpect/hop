// The sentence builders against the examples of docs/internals.md part 7
// and the notes. These are the server's words; a change here is a change of
// the product's words.
import { describe, expect, it } from "vitest";
import {
  actPhrase, allowWords, allowedSentence, askedIn, askedOut, cardSentence, deniedSentence, deviceState, givesWords,
  leftWords, lineFor, needsWords, openSentence, requestSentence, ruleAction, ruleName, setRuleText, spanWords, timeWords,
} from "./words";

const dev = { username: "dev", name: "Dev Mehta" };
const sana = { username: "sana", name: "Sana Kapoor" };
const aditya = { username: "aditya", name: "Aditya Rao" };
const priya = { username: "priya", name: "Priya Nair" };
const ashish = { username: "ashish", name: "Ashish Gupta" };

describe("the request sentence (decision 32)", () => {
  it("names who, the action, the resource and the time asked", () => {
    const s = requestSentence(dev, "read", "project-atlas", "span", 3600);
    expect(s.text).toBe("Dev Mehta's agent is requesting to read project-atlas for 1 hour");
    // the parts of contract 3.4, word for word
    expect(s.parts).toEqual([
      { t: "Dev Mehta", m: "who" }, { t: "'s agent is requesting to " }, { t: "read", m: "act" },
      { t: " " }, { t: "project-atlas", m: "res" }, { t: " for " }, { t: "1 hour", m: "time" },
    ]);
  });
  it("joins the action to the resource the way the action reads", () => {
    expect(requestSentence(priya, "read event titles", "Calendar", "once", null).text)
      .toBe("Priya Nair's agent is requesting to read event titles on Calendar once");
    expect(requestSentence(aditya, "ask", "client-notes.md", "forever", null).text)
      .toBe("Aditya Rao's agent is requesting to ask about client-notes.md forever");
    expect(requestSentence(dev, "write", "project-atlas", "span", 7200).text)
      .toBe("Dev Mehta's agent is requesting to write to project-atlas for 2 hours");
  });
  it("uses the username when there is no display name", () => {
    expect(requestSentence({ username: "zed", name: "" }, "read", "x", "once", null).text).toBe("zed's agent is requesting to read x once");
  });
});

describe("spans and the Allow button", () => {
  it("says a span in days, hours or minutes", () => {
    expect(spanWords(3600)).toBe("1 hour");
    expect(spanWords(5400)).toBe("90 minutes");
    expect(spanWords(604800)).toBe("7 days");
    expect(spanWords(86400)).toBe("1 day");
  });
  it("puts the asked time on the card and on the button", () => {
    expect(timeWords("span", 3600)).toBe("for 1 hour");
    expect(timeWords("once", null)).toBe("once");
    expect(timeWords("forever", null)).toBe("forever");
    expect(allowWords("span", 7200)).toBe("2 hours");
    expect(allowWords("once", null)).toBe("once");
  });
  it("words the action with its joiner", () => {
    expect(actPhrase("read")).toBe("read");
    expect(actPhrase("ask")).toBe("ask about");
    expect(actPhrase("write")).toBe("write to");
    expect(actPhrase("get ride status")).toBe("get ride status on");
  });
});

describe("the grant line and the decision lines", () => {
  it("says what a live grant gives (decision 36)", () => {
    const s = openSentence(aditya, "read event titles", "Calendar");
    expect(s.text).toBe("Aditya Rao can read event titles on your Calendar");
    expect(s.parts).toEqual([
      { t: "Aditya Rao", m: "who" }, { t: " can " }, { t: "read event titles", m: "act" }, { t: " on your " }, { t: "Calendar", m: "res" },
    ]);
    expect(openSentence(ashish, "ask", "client-notes.md").text).toBe("Ashish Gupta can ask about your client-notes.md");
    expect(openSentence(dev, "read", "project-atlas").text).toBe("Dev Mehta can read your project-atlas");
  });
  it("says who decided", () => {
    expect(allowedSentence(false, priya, "get ride status", "Uber").text).toBe("You allowed Priya Nair to get ride status on Uber");
    expect(allowedSentence(true, aditya, "read event titles", "Calendar").text).toBe("Your rule allowed Aditya Rao to read event titles on Calendar");
    expect(deniedSentence(false, dev, "write", "project-atlas").text).toBe("You denied Dev Mehta write on project-atlas");
    // decision 20: "Your rule" is its own part, a link to the rule
    const ruled = deniedSentence(true, sana, "read", "project-atlas");
    expect(ruled.text).toBe("Your rule denied Sana Kapoor read on project-atlas");
    expect(ruled.parts[0]).toEqual({ t: "Your rule", m: "rule" });
  });
  it("words a request no decision covers, in and out", () => {
    expect(askedIn(priya, "get ride status", "Uber").text).toBe("Priya Nair's agent asked to get ride status on your Uber");
    expect(askedOut("Claude Code", ashish, "ask", "design-notes.md").text).toBe("Your Claude Code asked to ask about Ashish Gupta's design-notes.md");
    expect(askedOut("", ashish, "read", "x").text).toBe("Your agent asked to read Ashish Gupta's x");
  });
  it("picks an activity item's line as contract 3.9 says", () => {
    const base = { side: "in" as const, agent: "", person: sana, action: "read", resource: "project-atlas", period: "once" as const, period_seconds: null };
    expect(lineFor({ ...base, state: "waiting", basis: null }).text).toBe("Sana Kapoor's agent is requesting to read project-atlas once");
    expect(lineFor({ ...base, state: "ran", basis: "owner" }).text).toBe("You allowed Sana Kapoor to read project-atlas");
    expect(lineFor({ ...base, state: "failed", basis: "rule" }).text).toBe("Your rule allowed Sana Kapoor to read project-atlas");
    expect(lineFor({ ...base, state: "denied", basis: "rule" }).text).toBe("Your rule denied Sana Kapoor read on project-atlas");
    expect(lineFor({ ...base, state: "ran", basis: "grant" }).text).toBe("Sana Kapoor's agent asked to read your project-atlas");
    expect(lineFor({ ...base, state: "denied", basis: null }).text).toBe("Sana Kapoor's agent asked to read your project-atlas");
    expect(lineFor({ ...base, side: "out", agent: "Claude Code", state: "ran", basis: null }).text).toBe("Your Claude Code asked to read Sana Kapoor's project-atlas");
  });
});

describe("time left in the server's words", () => {
  it("rounds down, and says at least a minute", () => {
    expect(leftWords(6 * 86_400_000 + 3_600_000)).toBe("6 days");
    expect(leftWords(23 * 3_600_000 + 59 * 60_000)).toBe("23 hours");
    expect(leftWords(47 * 60_000 + 59_000)).toBe("47 minutes");
    expect(leftWords(10_000)).toBe("1 minute");
  });
});

describe("the rule card (01, The card's wording)", () => {
  it("writes the fixed sentence", () => {
    const [act, before] = ruleAction("read", ["read", "ask", "write"], true);
    expect(cardSentence(sana, false, act, before, "project-atlas", null, null).text)
      .toBe("Sana Kapoor (sana) cannot read or write your project-atlas, with no end.");
    const [a2, b2] = ruleAction("read", ["read", "ask", "write"], false);
    expect(cardSentence(dev, true, a2, b2, "project-atlas", null, "2027-03-14T00:00:00Z").text)
      .toBe("Dev Mehta (dev) can read your project-atlas until [[2027-03-14T00:00:00Z]].");
    const [a3, b3] = ruleAction("read event titles", ["read event titles", "find a free slot"], false);
    expect(cardSentence(aditya, true, a3, b3, "Calendar", "2026-12-10T15:30:00Z", "2026-12-11T00:30:00Z").text)
      .toBe("Aditya Rao (aditya) can read event titles on your Calendar from [[2026-12-10T15:30:00Z]] until [[2026-12-11T00:30:00Z]].");
    expect(cardSentence({ username: "sana", name: "" }, false, "read or write", " your ", "project-atlas", null, null).text)
      .toBe("sana cannot read or write your project-atlas, with no end.");
  });
  it("words a rule about every action", () => {
    expect(ruleAction("", ["read", "ask", "write"], false)).toEqual(["read, ask about or write", " to your "]);
    expect(ruleAction("", ["get ride status", "book a cab"], false)).toEqual(["get ride status or book a cab", " on your "]);
    expect(ruleAction("ask", ["read", "ask", "write"], false)).toEqual(["ask", " about your "]);
  });
  it("names a rule in English words", () => {
    expect(ruleName("sana", "project-atlas", "read", "deny", 7)).toBe("sana-project-atlas-read-deny-7");
    expect(ruleName("sara_k", "calendar", "read", "deny", 12)).toBe("sara_k-calendar-read-deny-12");
    expect(ruleName("aditya", "Calendar", "read event titles", "allow", 7)).toBe("aditya-calendar-read-event-titles-allow-7");
    expect(ruleName("dev", "client-notes.md", null, "deny", 3)).toBe("dev-client-notes.md-all-deny-3");
  });
});

describe("what an action needs and gives (02, What other people see)", () => {
  it("words them as the contract does", () => {
    expect(needsWords({ kind: "nothing" })).toBe("Nothing");
    expect(needsWords({ kind: "question" })).toBe("A question");
    expect(needsWords({ kind: "params", params: [{ name: "day", type: "date" }, { name: "length", type: "one_of", choices: ["15 minutes", "30 minutes", "60 minutes"] }] }))
      .toBe("day: a date. length: one of 15 minutes, 30 minutes or 60 minutes");
    expect(givesWords({ kind: "text" })).toBe("An answer in text");
    expect(givesWords({ kind: "file" })).toBe("A file, to keep");
    expect(givesWords({ kind: "fields", fields: [{ name: "slots", about: "a list of start and end times" }] })).toBe("slots: a list of start and end times");
  });
});

describe("the app's own words", () => {
  it("fills the chat box for Set a rule (contract 3.12)", () => {
    expect(setRuleText(dev, "read", "project-atlas")).toBe("Let Dev Mehta read project-atlas ");
    expect(setRuleText(aditya, "ask about", "client-notes.md")).toBe("Let Aditya Rao ask about client-notes.md ");
  });
  it("says how a device is", () => {
    const now = Date.parse("2026-12-10T11:43:00Z");
    expect(deviceState({ online: true, last_seen: "2026-12-10T11:42:51Z", answer_requests: true }, now)).toBe("online");
    expect(deviceState({ online: false, last_seen: "2026-12-10T03:43:00Z", answer_requests: false }, now)).toBe("last seen 8h ago · requests halted");
    expect(deviceState({ online: true, last_seen: null, answer_requests: false }, now)).toBe("online · requests halted");
  });
});
