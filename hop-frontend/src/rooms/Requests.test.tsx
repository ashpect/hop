// Requests (custom resources contract 7.3, 7.8): "From your agents" with a
// card for each agent's request, Approve and Review; the count in the top
// menu; a request card with typed values; and the room as an older server
// answers it (no proposals).
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { WaitingResponse } from "../api/types";
import { renderPage } from "../lib/testPage";
import { Menu } from "../ui/Menu";
import { Requests } from "./Requests";

const room = (w: WaitingResponse) => renderPage(<Requests />, { kind: "fixtures" }, [[["requests"], w]], "/requests");

describe("From your agents", () => {
  it("has a card for each agent's request, newest first, with Approve and Review", async () => {
    const { words, html } = room(await makeWorld().api.waiting());
    expect(words).toContain("From your agents · 2 " +
      "C Claude Code is requesting to add Notion MacBook · 2h ago Approve Review " +
      "H Hermes is requesting to change Uber MacBook · 4 days ago Approve Review Answered today");
    expect(html).toContain('<button type="button" class="btn btn-main " aria-label="Approve Claude Code’s request to add Notion">Approve</button>');
    expect(html).toContain('<a class="btn btn-second" aria-label="Review Hermes’s request to change Uber" href="/proposals/p-hermes-uber" data-discover="true">Review</a>');
    expect(html).toContain('href="/proposals/p-claude-notion"');
    expect(words).not.toContain("Nothing from your agents.");
    expect(words.match(/Deny/g)).toHaveLength(4); // the people's cards only
  });
  it("loses a card once it is approved", async () => {
    const api = makeWorld().api;
    await api.decideProposal("p-claude-notion", "approve");
    const { words } = room(await api.waiting());
    expect(words).toContain("From your agents · 1 H Hermes is requesting to change Uber");
    expect(words).not.toContain("add Notion");
  });
  it("says nothing waits, from a server that sends no proposals", async () => {
    const { requests, connections } = await makeWorld().api.waiting();
    expect(room({ requests, connections }).words).toContain("From your agents · 0 Nothing from your agents.");
  });
});

describe("the count beside Requests", () => {
  it("counts the people's requests and the agents' own", async () => {
    const w = await makeWorld().api.waiting();
    const menu = (x: WaitingResponse) => renderPage(<Menu />, { kind: "fixtures" }, [[["requests"], x]]).words;
    expect(menu(w)).toContain("Requests 6 waiting");
    expect(menu({ requests: w.requests, connections: [] })).toContain("Requests 4 waiting");
  });
});

describe("a request card", () => {
  it("shows the typed values of a custom action, in the order sent", async () => {
    const w = await makeWorld().api.waiting();
    const priya = w.requests.find((r) => r.id === "w-priya-cal")!;
    const typed = { ...priya, inputs: { params: { day: "2026-12-21", length: "30" } } };
    const { html, words } = room({ requests: [typed], connections: [] });
    expect(html).toContain('<div class="req-params"><span><code>day</code> 2026-12-21</span><span> · <code>length</code> 30</span></div>');
    expect(words).toContain("MacBook · asked 31m ago day 2026-12-21 · length 30 Allow");
  });
  it("shows an ask's question, and no typed values where there are none", async () => {
    const w = await makeWorld().api.waiting();
    const { html, words } = room({ requests: w.requests.filter((r) => !r.inputs.params), connections: [] });
    expect(words).toContain("“What is client A’s timeline?”");
    expect(html).not.toContain("req-params");
  });
});
