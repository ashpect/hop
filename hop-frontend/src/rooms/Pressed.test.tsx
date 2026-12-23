// The buttons of an agent's request and of "Add a custom resource", pressed
// (custom resources contract 7.3, 7.4, 7.7): which answer each one sends,
// where the page goes after it, and what Copy copies. A page rendered to
// markup has no clicks, so each button keeps its onClick by its words, and the
// test calls it.
import type { ReactElement, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeWorld } from "../api/fixtures";
import { renderPage } from "../lib/testPage";
import { AgentCard } from "../ui/AgentCard";
import { ProposalPage } from "./Proposal";
import { Resources } from "./Resources";

const pressed = vi.hoisted(() => ({ sent: [] as unknown[], on: new Map<string, () => unknown>() }));
vi.mock("../lib/queries", async (orig) => ({
  ...(await orig<typeof import("../lib/queries")>()),
  useDecideProposal: (after?: () => void) => ({ mutate: (v: unknown) => (pressed.sent.push(v), after?.()), isPending: false }),
}));
vi.mock("react-router-dom", async (orig) => ({
  ...(await orig<typeof import("react-router-dom")>()),
  useNavigate: () => (to: string) => pressed.sent.push({ went: to }),
}));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  const keep = <P extends { children?: ReactNode; onClick?: (e: never) => unknown }>(Button: (p: P) => ReactElement) => (p: P) => {
    pressed.on.set(String(p.children), () => p.onClick?.(undefined as never));
    return Button(p);
  };
  return { ...parts, MainButton: keep(parts.MainButton), StopButton: keep(parts.StopButton) };
});

afterEach(() => {
  pressed.sent.length = 0;
  pressed.on.clear();
  vi.unstubAllGlobals();
});

const world = makeWorld().api;

describe("an agent's request, answered", () => {
  it("Approve and Deny on its page send their own answers, then go to Home", async () => {
    const p = await world.proposal("p-claude-notion");
    renderPage(<ProposalPage />, { kind: "fixtures" }, [[["proposal", p.id], p]], `/proposals/${p.id}`, "/proposals/:id");
    pressed.on.get("Approve")!();
    pressed.on.get("Deny")!();
    expect(pressed.sent).toEqual([{ id: p.id, answer: "approve" }, { went: "/" }, { id: p.id, answer: "deny" }, { went: "/" }]);
  });
  it("while another agent's request waits, an answer goes back to From your agents", async () => {
    const p = await world.proposal("p-claude-notion");
    renderPage(<ProposalPage />, { kind: "fixtures" }, [[["proposal", p.id], p], [["requests"], await world.waiting()]], `/proposals/${p.id}`, "/proposals/:id");
    pressed.on.get("Deny")!();
    expect(pressed.sent).toEqual([{ id: p.id, answer: "deny" }, { went: "/?waiting=agents" }]);
  });
  it("Approve on its card on Home approves it", async () => {
    const card = (await world.waiting()).proposals![1];
    renderPage(<AgentCard p={card} now={Date.parse(card.created_at)} />, { kind: "fixtures" });
    pressed.on.get("Approve")!();
    expect(pressed.sent).toEqual([{ id: card.id, answer: "approve" }]);
  });
});

describe("Copy in Add a custom resource", () => {
  it("copies the sentence without its quotes", async () => {
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    renderPage(<Resources />, { kind: "fixtures" }, [[["resources"], await world.resources()], [["devices"], { devices: [] }]], "/resources?add=custom");
    await pressed.on.get("Copy")!();
    expect(writeText).toHaveBeenCalledWith("Set up a custom resource in hop: My calendar, so people can find a free slot.");
  });
});
