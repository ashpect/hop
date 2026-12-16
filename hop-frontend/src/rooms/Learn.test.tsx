// The learn pages (design: ShareLearn, HopLearn, CustomLearn): the owner is
// the owner, the others Dev Mehta and Ashish, or Priya for an Ashish; the
// pictures of buttons are hidden, and nothing on them is a form.
import { describe, expect, it } from "vitest";
import type { ReactElement } from "react";
import type { Me } from "../api/types";
import { renderPage } from "../lib/testPage";
import css from "../ui/hop.css?raw";
import { LearnCustom, LearnHop, LearnSharing } from "./Learn";

const maya: Me = { id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", timezone: "UTC" };
const ashish: Me = { id: "u-ashish", username: "ashish", name: "Ashish Gupta", email: "a@example.com", timezone: "UTC" };
const page = (el: ReactElement, me: Me, at: string) => renderPage(el, { kind: "standalone" }, [[["me"], me]], at);

describe("the learn pages", () => {
  it("a hop in and a hop out, side by side, with the owner in them", () => {
    const { words } = page(<LearnHop />, maya, "/learn/hop");
    expect(words).toContain("“When does client A launch? Ask Maya.”");
    expect(words).toContain("Maya Iyer ’s agent is requesting to find a free slot on Calendar once Allowed by Ashish");
    expect(words).toContain("His agent finds a free slot.");
    expect(words).toContain("“Ashish is free on Thursday at 2 PM.”");
  });
  it("hops out to Priya when the owner is an Ashish", () => {
    const { words } = page(<LearnHop />, ashish, "/learn/hop");
    expect(words).toContain("“Hey, hop over to Priya and get a free slot from her calendar.”");
    expect(words).toContain("Her agent finds a free slot.");
    expect(words).toContain("opened by her agent");
    expect(words).not.toContain("hop over to Ashish");
  });
  it("shows buttons as pictures, and the page it is in the Learn menu", () => {
    const { html, words } = page(<LearnSharing />, maya, "/learn/sharing");
    expect(words).toContain("Dev Mehta ’s agent is requesting to ask about client-notes.md for 1 hour “When does client A launch?” Allow 1 hour Deny");
    expect(html).toContain('<div aria-hidden="true" class="req-row">');
    expect(html).toContain('aria-current="page" href="/learn/sharing"');
    expect(html).not.toMatch(/<form|<input/);
    expect(html.match(/role="switch"/g)).toHaveLength(3);
  });
  it("never breaks a marked name inside, client-notes.md at its hyphen", () => {
    const { html } = page(<LearnSharing />, maya, "/learn/sharing");
    expect(html).toContain('<main class="page learn-page">');
    expect(html).toContain('<span class="m-b m-res">client-notes.md</span>');
    expect(css).toMatch(/\.learn-page \.m-b \{ white-space: nowrap; \}/);
  });
  it("custom resources end at the pop-up on Resources", () => {
    const { html, words } = page(<LearnCustom />, maya, "/learn/custom");
    expect(words).toContain("You allow it, and Claude Code answers: Thursday 2 PM, Friday 11 AM. You’re always in control.");
    expect(html).toContain('href="/resources?add=custom"');
  });
});
