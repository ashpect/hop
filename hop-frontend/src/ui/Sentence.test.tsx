// Rendering a server sentence: the marks (hop-design.md 5.2), "Your rule" as
// a link to the rule, curly apostrophes and [[moments]] in local time.
import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router-dom";
import type { Sentence as S } from "../api/types";
import { cardSentence, deniedSentence, requestSentence } from "../lib/words";
import { Sentence } from "./Sentence";

const html = (s: S, opts: { ruleId?: number; quiet?: boolean; noLink?: boolean; cannot?: boolean } = {}) =>
  renderToStaticMarkup(<MemoryRouter><Sentence s={s} {...opts} /></MemoryRouter>);

describe("the marked sentence", () => {
  it("marks who, the action, the resource and the time, and curls the apostrophe", () => {
    const out = html(requestSentence({ username: "dev", name: "Dev Mehta" }, "read", "project-atlas", "span", 3600));
    expect(out).toBe(
      '<span><span class="m-b m-who">Dev Mehta</span>’s agent is requesting to <em class="m-act">read</em> ' +
        '<span class="m-b m-res">project-atlas</span> for <span class="m-b m-time">1 hour</span></span>',
    );
  });
  it("makes Your rule a link to that rule (decision 20)", () => {
    const out = html(deniedSentence(true, { username: "sana", name: "Sana Kapoor" }, "read", "project-atlas"), { ruleId: 7 });
    expect(out).toMatch(/^<span><a class="m-rule" href="\/rules\?rule=7"[^>]*>Your rule<\/a> denied /);
  });
  it("shows a moment as a <time> in local words", () => {
    const s = cardSentence({ username: "dev", name: "Dev Mehta" }, true, "read", " your ", "project-atlas", null, "2026-12-10T12:30:00Z");
    const out = html(s);
    expect(out).toContain('<time dateTime="2026-12-10T12:30:00Z"');
    expect(out).not.toContain("[[");
  });
  it("writes Your rule as words inside a link, so links never nest", () => {
    const out = html(deniedSentence(true, { username: "sana", name: "Sana Kapoor" }, "read", "project-atlas"), { ruleId: 7, noLink: true });
    expect(out).toMatch(/^<span><span class="m-rule">Your rule<\/span> denied /);
    expect(out).not.toContain("<a ");
  });
  it("says cannot in red on the card a deny rule is saved from, and keeps every word", () => {
    const sana = { username: "sana", name: "Sana Kapoor" };
    const s = cardSentence(sana, false, "read or write", " your ", "project-atlas", null, null);
    const out = html(s, { cannot: true });
    expect(out).toContain('<span class="m-no">cannot</span>');
    expect(out.replace(/<[^>]+>/g, "")).toBe("Sana Kapoor (sana) cannot read or write your project-atlas, with no end.");
    // an allow card has no red word, and neither has a list
    expect(html(cardSentence(sana, true, "read", " your ", "project-atlas", null, null), { cannot: true })).not.toContain("m-no");
    expect(html(s)).not.toContain("m-no");
  });
  it("is quiet in lists", () => {
    expect(html({ text: "x", parts: [{ t: "x", m: "who" }] }, { quiet: true })).toBe('<span class="quiet"><span class="m-b m-who">x</span></span>');
  });
});
