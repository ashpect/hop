// An agent's request, opened (custom resources contract 7.4), and the custom
// resource's page it sets up (7.5, 7.6): every line word for word from the
// sample world, the exact call open on the request and folded on the
// resource, the prompt read only, and the pages as an older server answers
// them (no setup).
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import { ApiError } from "../api/http";
import type { Proposal, Resource } from "../api/types";
import { renderPage } from "../lib/testPage";
import { proposalAnswered } from "../lib/words";
import { ProposalPage } from "./Proposal";
import { ResourcePage } from "./Resource";

const world = makeWorld().api;
const { devices } = await world.devices();
const notion = await world.proposal("p-claude-notion");
const uber = await world.proposal("p-hermes-uber");
const { resources } = await world.resources();

const page = (p: Proposal | Error, id = p instanceof Error ? "p-gone" : p.id) => {
  const out = renderPage(<ProposalPage />, { kind: "fixtures" }, [[["proposal", id], p], [["devices"], { devices }], [["resources"], { resources }]],
    `/proposals/${id}`, "/proposals/:id");
  return { ...out, words: out.words.replace(/&quot;/g, '"') };
};
const resourcePage = (r: Resource) =>
  renderPage(<ResourcePage />, { kind: "fixtures" }, [[["resources"], { resources: [r] }], [["devices"], { devices }],
    [["grants", { resource: r.id }], { grants: [] }], [["activity", { resource: r.id, state: "allowed,denied,lapsed,ran,failed", limit: 5 }], { items: [] }]],
    `/resources/${r.id}`, "/resources/:id");

describe("the page of an agent's request", () => {
  it("an add: every line, the exact call open, Approve and Deny", () => {
    const { words, html } = page(notion);
    expect(words).toBe(
      "Home N Notion Set up by Claude Code MacBook · online Claude Code is requesting to add Notion " +
      "What others may do Read my project page starts on " +
      "Agent’s internal prompt visible only to you Open the project page and give back a summary of at most five lines. Never give back comments or the names of people. " +
      "Required parameters for agent None. It takes no input. Agent responds with summary a short summary of the page " +
      "Calls notion-fetch in Notion once, the same way each time. " +
      'The exact call This is what is sent to Notion each time. { "id": "project-atlas" } ' + // no params: no values to put in
      "Tried on MacBook with sample values. Each call was stopped before it was sent. Prompts are visible only to you. Approve Deny");
    expect(html).toContain('<pre class="call">{\n  &quot;id&quot;: &quot;project-atlas&quot;\n}</pre>');
    expect(html).not.toContain("<details");
    expect(html).not.toMatch(/role="switch"|<input|<textarea/);
    expect(html).toContain('<a class="back" href="/?waiting=agents" data-discover="true">'); // back to Home, its agents' tab
    expect(html).toMatch(/<button type="button" class="btn btn-main [^"]*">Approve<\/button><button type="button" class="btn-stop [^"]*">Deny<\/button>/);
  });
  it("a change: its notes above the actions, what changes something, and each kept action keeps its switch", () => {
    const { words } = page(uber);
    expect(words).toContain("U Uber Set up by Hermes MacBook · online Hermes is requesting to change Uber " +
      "Uber keeps working as it is until you approve. People who already hold an action keep it. What others may do Get ride status stays on");
    expect(words).toContain("Book a cab stays off");
    expect(words).not.toContain("starts on");
    const added = { ...uber, actions: [...uber.actions, { ...uber.actions[0], name: "rate the driver" }] };
    expect(page(added).words).toContain("Rate the driver starts on");
    expect(words).toContain("Required parameters for agent pickup one of Home, Office or Airport drop one of Home, Office or Airport " +
      "Agent responds with fare an amount driver a name eta minutes " +
      "Calls book_ride in Uber once. hop fills in pickup and drop from the request. This action changes something in Uber. " +
      'The exact call This is what is sent to Uber each time. hop puts the request’s values where {name} stands. { "pickup": "{pickup}", "drop": "{drop}" }');
    expect(words.match(/This action changes something/g)).toHaveLength(1);
  });
  it("one that no longer waits: its line in place of the sentence, and no buttons", () => {
    const lines: [Proposal["state"], string][] = [
      ["approved", "Approved."], ["denied", "Denied."], ["replaced", "A newer one from Claude Code took its place."], ["gone", "Its device was removed."]];
    for (const [state, line] of lines) {
      const { words, html } = page({ ...notion, state, decided_at: "2026-12-10T11:00:00Z" });
      expect(words).toContain(`MacBook · online ${line} What others may do Read my project page Agent’s`); // no "starts on": it is answered
      expect(words).not.toContain("is requesting to");
      expect(html).not.toMatch(/>Approve<|>Deny</);
    }
  });
  it("one that is not there: says so, with the way back", () => {
    expect(page(new ApiError("proposal not found", 404)).words).toBe("Home This request is not here any more.");
    expect(page(new ApiError("hop cannot reach the server right now.", 0)).words).toBe("hop cannot reach the server right now.");
  });
  it("the toast after an answer", () => {
    expect(proposalAnswered(notion, "approve")).toBe("Approved. Notion shows in Resources once MacBook has it, with every action on.");
    expect(proposalAnswered(uber, "approve")).toBe("Approved. The new Uber takes the place of the old one once MacBook has it.");
    expect(proposalAnswered(uber, "deny")).toBe("Denied. Nothing changes.");
  });
});

describe("a custom resource's page", () => {
  const cal = resources.find((r) => r.name === "Calendar")!;
  it("shows each prompt read only, and the exact call folded", () => {
    const { words, html } = resourcePage(cal);
    expect(words).toContain("Find a free slot on Agent’s internal prompt visible only to you " +
      "Look at the calendar for the day asked. Return the free times that are at least as long as the length asked. Never return titles. " +
      "Required parameters for agent day a date, from today to 60 days ahead length one of 15, 30 or 60 Agent responds with slots a list of start and end times " +
      "Calls suggest_time in Google Calendar once. hop fills in day and length from the request. The exact call This is what is sent to Google Calendar each time.");
    expect(words).toContain("To change it, ask Claude Code. Prompts are visible only to you.");
    expect(words).not.toContain("Prompts stay on this device.");
    expect(html.match(/<details class="call-fold"><summary class="field-head">The exact call<\/summary>/g)).toHaveLength(2);
    expect(html).not.toMatch(/<input|<textarea|contenteditable/);
    expect(words).not.toContain("is requesting to change");
  });
  it("says when a change waits, with Review", () => {
    const { words, html } = resourcePage(resources.find((r) => r.name === "Uber")!);
    expect(words).toContain("What others may do Hermes is requesting to change Uber. Review →");
    expect(html).toContain('href="/proposals/p-hermes-uber"');
  });
  it("from an older server, with no setup: what the server has, as before", () => {
    const { setup: _, ...old } = cal;
    const { words, html } = resourcePage(old);
    expect(words).toContain("Find a free slot on Required parameters for agent day a date length one of 15, 30 or 60 Agent responds with slots a list of start and end times");
    expect(words).toContain("Prompts stay on this device.");
    expect(words).not.toMatch(/internal prompt|exact call|To change it/);
    expect(html).not.toContain("<details");
  });
});
