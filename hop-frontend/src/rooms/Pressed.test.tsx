// Approve on an agent's request on Home, pressed: it sends the actions its card
// has picked at first, so one that changes something starts switched off, and
// with nothing picked there is only Review. A page rendered to markup has no
// clicks, so each button keeps its onClick by its words, and the test calls it.
import type { ReactElement, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../api";
import { makeWorld } from "../api/fixtures";
import type { ProposalCard } from "../api/types";
import { proposalBox } from "../lib/claudeBox";
import { renderPage } from "../lib/testPage";
import { AgentCard } from "../ui/AgentCard";

const pressed = vi.hoisted(() => ({ said: [] as string[], on: new Map<string, () => unknown>() }));
vi.mock("../components/Toast", () => ({ toast: (msg: string) => pressed.said.push(msg) }));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  const keep = <P extends { children?: ReactNode; onClick?: (e: never) => unknown }>(Button: (p: P) => ReactElement) => (p: P) => {
    pressed.on.set(String(p.children), () => p.onClick?.(undefined as never));
    return Button(p);
  };
  return { ...parts, MainButton: keep(parts.MainButton) };
});

afterEach(() => {
  pressed.said.length = 0;
  pressed.on.clear();
  vi.restoreAllMocks();
});

const world = makeWorld().api;
const [notion, uber] = (await world.waiting()).proposals!;
const { resources } = await world.resources();
const full = { [notion.id]: await world.proposal(notion.id), [uber.id]: await world.proposal(uber.id) };
const card = (p: ProposalCard, detail = full[p.id], more: [unknown[], unknown][] = [[["resources"], { resources }]]) =>
  renderPage(<AgentCard p={p} now={Date.parse(p.created_at)} />, { kind: "fixtures" }, [[["proposal", p.id], detail], ...more]);

describe("Approve on an agent's request on Home", () => {
  it("sends what is picked at first, and says how many are on", async () => {
    const decide = vi.spyOn(api, "decideProposal").mockResolvedValue({ proposal: full[uber.id] });
    card(uber);
    pressed.on.get("Approve")!();
    await vi.waitFor(() => expect(pressed.said).toEqual(["Approved. The new Uber takes the place of the old one once MacBook has it, with 1 of 2 actions on."]));
    expect(decide).toHaveBeenCalledWith("p-hermes-uber", "approve", ["get ride status"]);
    decide.mockResolvedValue({ proposal: full[notion.id] });
    card(notion);
    pressed.on.get("Approve")!();
    await vi.waitFor(() => expect(pressed.said[1]).toBe("Approved. Notion shows in Resources once MacBook has it, with every action on."));
    expect(decide).toHaveBeenLastCalledWith("p-claude-notion", "approve", ["read my project page"]);
  });
  it("leaves out what the owner crossed out on its card, or on the one Change was pressed on", async () => {
    const decide = vi.spyOn(api, "decideProposal").mockResolvedValue({ proposal: full[uber.id] });
    const two = { ...full[uber.id], kind: "add" as const, actions: [{ ...full[uber.id].actions[0], name: "rate the driver" }, ...full[uber.id].actions] };
    const own = { "rate the driver": false, "book a cab": true };
    for (const o of [{ of: uber.id, changed: "" }, { of: "p-before", changed: uber.id }]) {
      card(uber, two, [[["box", proposalBox(uber)], { own, ...o }]]);
      pressed.on.get("Approve")!();
      await vi.waitFor(() => expect(decide).toHaveBeenCalledOnce());
      expect(decide).toHaveBeenCalledWith("p-hermes-uber", "approve", ["get ride status"]);
      decide.mockClear();
    }
  });
  it("is not there when every action changes something: the owner picks in Review", () => {
    const all = { ...full[notion.id], actions: full[notion.id].actions.map((a) => ({ ...a, changes: true })) };
    expect(card(notion, all).words).toMatch(/2h ago|just now/);
    expect(card(notion, all).html).not.toContain("Approve");
    expect(card(notion, all).words).toMatch(/Review$/);
  });
  it("waits for a change's switches before it can be pressed", () => {
    expect(card(uber, full[uber.id], []).html).toMatch(/<button[^>]*disabled=""[^>]*>Approve<\/button>/);
    expect(card(uber).html).not.toContain("disabled");
  });
});
