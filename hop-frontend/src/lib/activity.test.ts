// Activity (hop-design.md 6.6): what an exchange came to, its words, the
// search across people, resources and words, and the summary for today.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { ActivityItem } from "../api/types";
import {
  activitySummary, agoShort, answeredBy, askedBy, dayLabel, foot, hopStatus, itemMatches, outcome, preview, questionNo, resultWords, rowWhat, rowWho,
} from "./activity";

const NOW = Date.parse("2026-12-10T11:43:00Z");
const world = () => makeWorld({ now: () => NOW }).api;
const byId = async (id: string) => (await world().activity({ side: "all", id })).items[0];

describe("one exchange", () => {
  it("an answered question: who asked, what answered, its number in the week", async () => {
    const i = await byId("h-ashish-notes");
    expect(outcome(i)).toBe("ok");
    expect(askedBy(i)).toBe("Ashish’s agent asked");
    expect(answeredBy(i)).toBe("Your client-notes.md answered");
    expect(preview(i)).toBe("Client A's launch is planned for 14 March.");
    expect(questionNo(i.question_no!, i.budget)).toBe("4th of 10 questions this week");
    expect(rowWho(i)).toBe("Ashish Gupta");
    expect(rowWhat(i)).toBe("client-notes.md · Ask");
  });
  it("a request that did not go through says what the asker was told", async () => {
    const i = await byId("a-dev-atlas");
    expect(outcome(i)).toBe("stop");
    expect(answeredBy(i)).toBe("Did not go through");
    expect(preview(i)).toBe("Denied by the owner.");
    const waiting = await byId("w-sana-uber");
    expect(outcome(waiting)).toBe("wait");
    expect(preview(waiting)).toBe("Access request not approved yet.");
  });
  it("a request taken back while it waited did not go through, with the asker's sentence", async () => {
    const i = await byId("t-priya-book");
    expect(preview(i)).toBe("Taken back by the asker.");
    expect(hopStatus(i)).toEqual(["did not go through", "stop"]);
  });
  it("an answer that ran and was taken back keeps the answer, with the sentence under it", async () => {
    const i = await byId("t-dev-notes");
    expect(preview(i)).toBe("A fixed monthly fee, reviewed in June.");
    expect(foot(i)).toBe("Taken back by the asker. The file itself never left.");
    expect(foot(await byId("h-ashish-notes"))).toBe("The file itself never left.");
    expect(foot(await byId("a-dev-atlas"))).toBe("Nothing ran and nothing went back.");
  });
  it("a custom run that may have gone through never says that nothing ran, and gives the owner the device's reason", async () => {
    const i = await byId("f-sana-cab");
    expect(preview(i)).toBe("The request could not be completed. It may have gone through, so check before you send it again.");
    expect(answeredBy(i)).toBe("No answer came back");
    expect(foot(i)).toBe("hop cannot tell whether it ran. Nothing went back. book_ride gave back an error.");
    expect(foot({ ...i, detail: undefined })).toBe("hop cannot tell whether it ran. Nothing went back.");
    expect(hopStatus(i)).toEqual(["no answer", "stop"]);
    expect(foot({ ...i, side: "out", detail: undefined })).toBe(""); // the asker has the told sentence
  });
  it("one that failed before its call gives the reason, and one from an older server reads as before", async () => {
    const i = { ...(await byId("f-sana-cab")), may_have_run: false };
    expect(foot(i)).toBe("Nothing went back. book_ride gave back an error.");
    expect(answeredBy(i)).toBe("Did not go through");
    expect(foot({ ...i, may_have_run: undefined, detail: undefined })).toBe("Nothing ran and nothing went back.");
  });
  it("the device's reason names the device, as the owner may read it on another one", async () => {
    const i = { ...(await byId("f-sana-cab")), may_have_run: false, device: { id: "home", name: "Maya$'s Mac" } }; // $' must stay as it is
    expect(foot({ ...i, detail: "Claude Code is not connected on this device." })).toBe("Nothing went back. Claude Code is not connected on Maya$'s Mac.");
    expect(foot({ ...i, detail: "Claude Code was not found on this Mac" })).toBe("Nothing went back. Claude Code was not found on Maya$'s Mac");
    const none = "This device has no agent that runs custom resources.";
    expect(foot({ ...i, may_have_run: true, detail: none })).toBe("hop cannot tell whether it ran. Nothing went back. Maya$'s Mac has no agent that runs custom resources.");
    expect(foot({ ...i, device: null, detail: none })).toBe("Nothing went back. The device has no agent that runs custom resources."); // removed since
  });
  it("a custom run that ran is answered, though the server says of it too that its call may have gone out", async () => {
    const i = { ...(await byId("y-priya-uber")), may_have_run: true };
    expect(answeredBy(i)).toBe("Your Uber answered");
    expect(hopStatus(i)).toEqual(["answered", "ok"]);
    expect(foot(i)).toBe("");
    expect(activitySummary([i], Date.parse(i.created_at))).toBe("Today, 1 answered.");
  });
  it("Hop out: the owner's own agent asked someone else", async () => {
    const i = await byId("o-ashish-design");
    expect(askedBy(i)).toBe("Your Claude Code asked");
    expect(answeredBy(i)).toBe("Ashish’s design-notes.md answered");
    expect(rowWho(i)).toBe("Your Claude Code");
    expect(rowWhat(i)).toBe("Ashish Gupta’s design-notes.md · Ask");
    expect(hopStatus(await byId("o-ashish-launch"))).toEqual(["waiting on Ashish", "wait"]);
    expect(hopStatus(await byId("w-dev-atlas"))).toEqual(["waiting on you", "wait"]);
  });
  it("words each kind of result", () => {
    expect(resultWords({ kind: "version", name: "client-notes.v2.md" })).toBe("A new version was saved as client-notes.v2.md.");
    expect(resultWords({ kind: "file", name: "project-atlas.zip" })).toBe("Handed over project-atlas.zip.");
    expect(resultWords({ kind: "fields", fields: { slots: "11:00 to 12:30" } })).toBe("11:00 to 12:30");
    expect(resultWords({ kind: "fields", fields: { status: "On the way", eta: "4" } })).toBe("status: On the way. eta: 4");
    expect(resultWords({ kind: "fields", fields: { slots: "" } })).toBe("slots: nothing");
    expect(resultWords({ kind: "fields", fields: { status: "On the way", eta: " " } })).toBe("status: On the way. eta: nothing");
    expect(resultWords(null)).toBe("");
    // a file that was withheld was not handed over
    const read = { state: "ran", result: { kind: "file", name: "client-notes.md" } };
    expect(preview({ ...read, reason: "revoked" } as ActivityItem)).toBe("client-notes.md was not handed over.");
    expect(preview({ ...read, reason: null } as ActivityItem)).toBe("Handed over client-notes.md.");
  });
  it("counts the week's questions in order", () => {
    expect([1, 2, 3, 11, 12, 13, 21, 22].map((n) => questionNo(n, 10).split(" ")[0])).toEqual(["1st", "2nd", "3rd", "11th", "12th", "13th", "21st", "22nd"]);
  });
});

describe("the search", () => {
  const all = async () => (await world().activity({ side: "in", limit: 200 })).items;
  const hits = async (q: string) => (await all()).filter((i) => itemMatches(i, q, NOW)).map((i) => i.id);
  it("finds people by name and username", async () => {
    expect(await hits("ashish")).toEqual(["h-ashish-notes", "y-ashish-notes"]);
    expect(await hits("Aditya Rao")).toEqual(["w-aditya-notes", "h-aditya-slot", "a-aditya-cal"]);
  });
  it("finds resources, actions, and the words of a question or an answer", async () => {
    expect(await hits("PROJECT-ATLAS")).toEqual(["w-dev-atlas", "a-dev-atlas", "e-sana-atlas"]);
    expect(await hits("timeline")).toEqual(["w-aditya-notes"]);
    expect(await hits("riya shah")).toEqual(["y-ashish-notes"]);
    expect(await hits("client a’s launch")).toEqual(["h-ashish-notes"]); // a curly apostrophe finds a straight one
    expect(await hits("not approved yet")).toEqual(["w-dev-atlas", "w-sana-uber", "w-priya-cal", "w-aditya-notes"]);
  });
  it("finds the day, and nothing for words that are nowhere", async () => {
    expect((await hits("yesterday")).length).toBeGreaterThan(0);
    expect(await hits("zebra")).toEqual([]);
    expect((await hits("  ")).length).toBe((await all()).length);
  });
});

describe("time words", () => {
  it("labels today and yesterday", () => {
    expect(dayLabel(new Date(NOW).toISOString(), NOW)).toMatch(/^Today · /);
    expect(dayLabel(new Date(NOW - 86_400_000).toISOString(), NOW)).toMatch(/^Yesterday · /);
    expect(dayLabel(new Date(NOW - 3 * 86_400_000).toISOString(), NOW)).not.toMatch(/^(Today|Yesterday)/);
  });
  it("says a short time for a narrow column", () => {
    const ago = (ms: number) => agoShort(new Date(NOW - ms).toISOString(), NOW);
    expect([ago(20_000), ago(5 * 60_000), ago(3 * 3_600_000), ago(2 * 86_400_000)]).toEqual(["now", "5m", "3h", "2d"]);
  });
  it("sums up today", () => {
    const item = (state: ActivityItem["state"], at = NOW - 60_000) => ({ state, created_at: new Date(at).toISOString() }) as ActivityItem;
    expect(activitySummary([item("ran"), item("ran"), item("denied"), item("waiting")], NOW)).toBe("Today, 2 answered and 2 did not go through.");
    expect(activitySummary([item("ran")], NOW)).toBe("Today, 1 answered.");
    expect(activitySummary([item("failed")], NOW)).toBe("Today, 1 did not go through.");
    const unsure = { ...item("failed"), may_have_run: true };
    expect(activitySummary([unsure], NOW)).toBe("Today, 1 got no answer.");
    expect(activitySummary([item("ran"), item("denied"), unsure], NOW)).toBe("Today, 1 answered, 1 did not go through and 1 got no answer.");
    expect(activitySummary([item("ran", NOW - 2 * 86_400_000)], NOW)).toBe("Nothing today yet.");
  });
});
