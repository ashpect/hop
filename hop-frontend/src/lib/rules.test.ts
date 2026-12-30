// Rules (hop-design.md 6.5): which rules still answer, what each did, how
// long each has, what ends soon, and what Edit and "Set a rule" put into the
// chat box (contract 3.12).
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import { changeText, doneText, editState, endedFirst, endsSoon, isActive, letText, newRuleIds, ruleDid, ruleEnded, ruleLeft, showingCard } from "./rules";

const NOW = Date.parse("2026-12-10T11:43:00Z");
const world = () => makeWorld({ now: () => NOW }).api;
const rule = async (id: number) => (await world().rules()).rules.find((r) => r.id === id)!;

describe("a rule in the list", () => {
  it("says what it did, by its kind", async () => {
    expect(ruleDid(await rule(7))).toBe("answered 1 request"); // allowed Aditya once today
    expect(ruleDid(await rule(3))).toBe("refused 1 request"); // denied Sana
    expect(ruleDid(await rule(9))).toBe("no requests yet");
    expect(ruleDid(await rule(8))).toBe("made 1 grant"); // Aditya's free slot: a grant, no request of today
  });
  it("says how long it has, or that it has no end", async () => {
    expect(ruleLeft(await rule(7), NOW)).toBe("47m remaining");
    expect(ruleLeft(await rule(3), NOW)).toBe("forever");
    expect(ruleLeft({ ...(await rule(9)), starts_at: "2026-12-10T15:30:00Z" }, NOW)).toMatch(/^starts /);
  });
  it("says how an ended rule ended", async () => {
    expect(isActive(await rule(17))).toBe(false);
    expect(ruleEnded(await rule(17))).toMatch(/^revoked on /);
    expect(ruleEnded(await rule(16))).toMatch(/^ran out on /);
  });
  it("does not answer once its resource went away, and says so", async () => {
    const gone = { ...(await rule(7)), resource: { ...(await rule(7)).resource, gone: true } };
    expect(isActive(gone)).toBe(false);
    expect(ruleEnded(gone)).toBe("its resource is gone");
    expect(endsSoon([gone], NOW)).toEqual([]);
    expect(endedFirst([gone]).map((r) => r.id)).toEqual([7]);
  });
  it("lists ended rules by when they stopped answering, the latest first", async () => {
    const { rules } = await world().rules();
    const ended = endedFirst(rules);
    expect(ended).toHaveLength(15);
    // ran out 4 days ago, ran out 5 days ago, revoked 5 and a half days ago
    expect(ended.slice(0, 3).map((r) => r.id)).toEqual([2, 16, 1]);
  });
  it("lists what ends within a week, soonest first", async () => {
    const { rules } = await world().rules();
    expect(endsSoon(rules, NOW).map((r) => r.id)).toEqual([7, 12]);
  });
});

describe("the chat box", () => {
  it("Edit on a saved rule puts that rule's sentence in it, as shown, the username with its @", async () => {
    expect(changeText(await rule(3))).toBe("Change this rule: Sana Kapoor (@sana) cannot read or write your project-atlas, with no end.".replace(/'/g, "’"));
    // the moment in the viewer's own words, with no [[token]] left
    expect(changeText(await rule(7))).toMatch(/^Change this rule: Aditya Rao \(@aditya\) can read event titles on your Calendar until [^[\]]+\.$/);
  });
  it("Edit on a saved rule also names that rule, which the next message replaces (04 open point 5)", async () => {
    const r = await rule(3);
    expect(editState(r)).toEqual({ say: changeText(r), replaces: 3 });
  });
  it("Set a rule on a person's page starts a sentence about them", () => {
    expect(letText({ username: "ashish", name: "Ashish Gupta" })).toBe("Let Ashish Gupta ");
    expect(letText({ username: "zed", name: "" })).toBe("Let zed ");
  });
});

describe("the conversation's reply", () => {
  it("finds the card that shows, the done line, and the rule that was saved", async () => {
    const api = world();
    const before = (await api.rules()).rules.map((r) => r.id);
    const asked = (await api.say("let priya read project atlas for 2 hours", "2026-12-10T17:13:00+05:30")).conversation;
    const card = showingCard(asked)!;
    expect(card.kind).toBe("add");
    const saved = (await api.acceptCard(card.id)).conversation;
    expect(showingCard(saved)).toBeNull();
    expect(doneText(saved)).toBe("hop will approve Priya's read requests on project-atlas for you.");
    const added = newRuleIds(before, (await api.rules()).rules);
    expect(added).toHaveLength(1);
    expect((await api.rule(added[0])).sentence.text).toBe("Priya Nair (priya) can read your project-atlas until [[2026-12-10T13:43:00Z]].");
    expect(doneText(null)).toBe("");
  });
});
