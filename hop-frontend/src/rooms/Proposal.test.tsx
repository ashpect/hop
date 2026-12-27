// An agent's request, opened (custom resources contract 7.4): what it asks and
// the one resource card, opened. And the custom resource's page it sets up
// (7.5, 7.6): a line for each action, and all of it as approved behind a closed
// "Prompt", read only; an action that takes a question reads as an ask; and the
// page as an older server answers it (no setup).
import { describe, expect, it, vi } from "vitest";
import { makeWorld } from "../api/fixtures";
import { ApiError } from "../api/http";
import type { Proposal, ProposalCard, Resource } from "../api/types";
import { renderPage } from "../lib/testPage";
import { proposalApproved } from "../lib/words";
import { ProposalPage } from "./Proposal";
import { ResourcePage } from "./Resource";

// A page rendered to markup does not follow a redirect: write it out instead.
vi.mock("react-router-dom", async (orig) => ({ ...(await orig<typeof import("react-router-dom")>()), Navigate: ({ to }: { to: string }) => `to ${to}` }));

const world = makeWorld().api;
const { devices } = await world.devices();
const notion = await world.proposal("p-claude-notion");
const uber = await world.proposal("p-hermes-uber");
const { resources } = await world.resources();

const page = (p: Proposal | Error, waiting: ProposalCard[] = [], id = p instanceof Error ? "p-gone" : p.id) => {
  const out = renderPage(<ProposalPage />, { kind: "fixtures" }, [[["proposal", id], p], [["devices"], { devices }], [["resources"], { resources }],
    [["requests"], { requests: [], connections: [], proposals: waiting }]],
    `/proposals/${id}`, "/proposals/:id");
  return { ...out, words: out.words.replace(/&quot;/g, '"') };
};
const resourcePage = (r: Resource) =>
  renderPage(<ResourcePage />, { kind: "fixtures" }, [[["resources"], { resources: [r] }], [["devices"], { devices }],
    [["grants", { resource: r.id }], { grants: [] }], [["activity", { resource: r.id, state: "allowed,denied,lapsed,ran,failed", limit: 5 }], { items: [] }]],
    `/resources/${r.id}`, "/resources/:id");

describe("the page of an agent's request", () => {
  it("an add: the sentence, the card opened, and no prompt or call in sight", () => {
    const { words, html } = page(notion);
    expect(words).toBe("Home A request from Claude Code. Claude Code is requesting to add Notion MacBook · online " +
      "N Notion From Notion. Proposed by Claude Code, 2h ago Add 1 action Read my project page Add an action What it does Change " +
      "Read my project page Returns a short summary of the project page. Prompt " +
      "Tried on MacBook with sample values. Each call was stopped before it was sent.");
    expect(html).toContain('<a class="back" href="/?waiting=agents" data-discover="true">'); // back to Home, its agents' tab
    expect(html).toContain('aria-label="Reject Notion"');
    expect(html).not.toMatch(/Open the project page|notion-fetch|>Approve<|>Deny</);
  });
  it("a change: its notes on the card, once, and each kept action starts as its switch is", () => {
    const { words, html } = page(uber);
    expect(words).toContain("Hermes is requesting to change Uber MacBook · online " +
      "U Uber From Uber. Change proposed by Hermes, 4 days ago Add 1 action Uber keeps working as it is until you approve. Every grant and rule on get ride status stays. " +
      "book a cab does something else now. Every grant on it ends, and every rule that allows it. A rule that blocks it stays. Get ride status");
    expect(words.match(/keeps working as it is/g)).toHaveLength(1);
    expect(html).toMatch(/aria-checked="true" class="act-chip"><svg.*?<\/svg>Get ride status</);
    expect(html).toMatch(/aria-checked="false" class="act-chip"><span[^>]*><\/span>Book a cab</);
    // what changed in an action stands under what it does
    expect(words).toContain("Book a cab Books a ride between two of the owner’s places. Prompt " +
      'In the call, stop_at is "confirmation". Before: not there. Gone from the prompt: “Report the fare and driver.” ' +
      "New in the prompt: “Stop at the confirmation screen and report the fare and driver.” Tried on MacBook");
  });
  it("an add whose name is taken: the name it gets, over its actions", async () => {
    expect(page(await world.proposal("p-home-calendar")).words).toContain("Claude Code is requesting to add Calendar Home server · last seen 8h ago · requests halted " +
      "C Calendar From Google Calendar. Proposed by Claude Code, 5 days ago Add 1 action You already have Calendar, so this one will be called Calendar (Home server). Read event titles");
  });
  it("one that no longer waits: its line on the card, and nothing to press but what it does", () => {
    const lines: [Proposal["state"], string][] = [
      ["approved", "Approved."], ["denied", "Rejected"], ["replaced", "A newer one from Claude Code took its place."], ["gone", "Its device was removed."]];
    for (const [state, line] of lines) {
      const { words, html } = page({ ...notion, state, decided_at: "2026-12-10T11:00:00Z" });
      expect(words).toContain(`A request from Claude Code. MacBook · online N Notion ${line}`);
      expect(words).not.toMatch(/is requesting to|Add 1 action|Undo/);
      expect(html).not.toContain('role="checkbox"');
    }
  });
  it("one that a newer one replaced, as after Change here: goes to that one", () => {
    const newer = { ...notion, id: "p-newer" }, other = { ...notion, id: "p-other", key: ".custom-other" };
    expect(page({ ...notion, state: "replaced" }, [other, newer]).words).toBe("to /proposals/p-newer");
    expect(page({ ...notion, state: "replaced" }, [other]).words).toContain("A newer one from Claude Code took its place.");
    expect(page(notion, [newer]).words).toContain("Add 1 action");
  });
  it("one that is not there: says so, with the way back", () => {
    expect(page(new ApiError("proposal not found", 404)).words).toBe("Home This request is not here any more.");
    expect(page(new ApiError("hop cannot reach the server right now.", 0)).words).toBe("hop cannot reach the server right now.");
  });
  it("the toast after Approve on Home says how many are on", () => {
    expect(proposalApproved(notion, 1, 1)).toBe("Approved. Notion shows in Resources once MacBook has it, with every action on.");
    expect(proposalApproved(notion, 2, 3)).toBe("Approved. Notion shows in Resources once MacBook has it, with 2 of 3 actions on.");
    expect(proposalApproved(uber, 1, 2)).toBe("Approved. The new Uber takes the place of the old one once MacBook has it, with 1 of 2 actions on.");
  });
});

describe("a custom resource's page", () => {
  const cal = resources.find((r) => r.name === "Calendar")!;
  it("has a line for each action, and its prompt and exact call behind a closed Prompt, read only", () => {
    const { words, html } = resourcePage(cal);
    expect(words).toContain("Find a free slot on Returns available time slots for a given date and duration. Prompt Agent’s internal prompt visible only to you " +
      "Look at the calendar for the day asked. Return the free times that are at least as long as the length asked. Never return titles. " +
      "Required parameters for agent day a date, from today to 60 days ahead length one of 15, 30 or 60 Agent responds with slots a list of start and end times " +
      "Calls suggest_time in Google Calendar once. hop fills in day and length from the request. The exact call This is what is sent to Google Calendar each time. hop puts the request’s values where {name} stands.");
    expect(words).toContain("To change it, ask Claude Code. Prompts are visible only to you.");
    expect(words).not.toContain("Prompts stay on this device.");
    expect(html.match(/<details class="call-fold"><summary class="field-head">Prompt<\/summary>/g)).toHaveLength(2);
    expect(html).not.toMatch(/<details[^>]* open|<input|<textarea|contenteditable/);
    expect(words).not.toContain("is requesting to change");
  });
  it("says before the fold that an action changes something, and what one gives when an older draft has no line", () => {
    const { words } = resourcePage(resources.find((r) => r.name === "Reminders")!);
    expect(words).toContain("See my reminders off reminders: a list of titles Prompt");
    expect(words).toContain("Mark one as done off Marks one of two reminders as done. This action changes something in the server at reminders.example.com. Prompt");
  });
  it("an action that takes a question reads as an ask", async () => {
    const w = makeWorld().api;
    await w.welcomeDone();
    await w.addIntegration("google-drive", ["ask about a file"], "https://drive.google.com/file/d/abc");
    const { words } = resourcePage((await w.resources()).resources.find((r) => r.name === "Google Drive")!);
    expect(words).toContain("Ask about a file on Answers questions about one selected file. Prompt");
    expect(words).toContain("Required parameters for agent A question Agent responds with An answer in text " +
      "Calls read_file_content in Google Drive once, the same way each time. The question goes to the model that reads what comes back.");
  });
  it("says when a change waits, with Review", () => {
    const { words, html } = resourcePage(resources.find((r) => r.name === "Uber")!);
    expect(words).toContain("What others may do Hermes is requesting to change Uber. Review →");
    expect(html).toContain('href="/proposals/p-hermes-uber"');
  });
  it("shows the exact call as it goes out: {{ is one brace, and a template with params says so", () => {
    const act = cal.setup!.actions[0];
    const call = (o: Partial<typeof act>) => {
      const { words } = resourcePage({ ...cal, setup: { ...cal.setup!, actions: [{ ...act, ...o }] } });
      return words.replace(/&quot;/g, '"').match(/The exact call This is what is sent to Google Calendar each time\. (.*?\}) (?=Find|To change)/)?.[1];
    };
    expect(call({ param_words: [], arguments: { query: "{{ viewer {{ name }} }}" } })).toBe('{ "query": "{ viewer { name } }" }');
    expect(call({ arguments: { query: "{{ day {day} }}" } })).toBe(
      'hop puts the request’s values where {name} stands, and one brace for {{ or }}. { "query": "{{ day {day} }}" }');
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
