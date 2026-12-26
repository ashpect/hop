// The text box for Claude Code (hop-design.md 5.14): its four steps, what brings
// it back, and which waiting a new proposal ends. Its state is in the query
// cache, outside any component, so it outlives the page.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { ApiError } from "../api/http";
import type { ProposalCard } from "../api/types";
import { COPIED, CUSTOM, appBox, arrived, boxOf, copyText, flips, openClaude, proposalBox, setBox, writeOut } from "./claudeBox";
import { queryClient } from "./queryClient";
import { customText, proposalSentence } from "./words";

let qc: QueryClient;
beforeEach(() => {
  qc = new QueryClient();
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const p = (id: string, name: string, app = "Notion", key = `.custom-${id}`): ProposalCard => ({
  id, agent: "Claude Code", kind: "add", name, key, server_words: app, device: { id: "dev-macbook", name: "MacBook" },
  sentence: proposalSentence("Claude Code", "add", name), created_at: "2026-12-10T11:43:00Z",
});

describe("Continue", () => {
  it("writes the words out, then shows them in the frame", async () => {
    let answer = (_: { words: string }) => {};
    const clear = vi.spyOn(api, "clearWords").mockReturnValue(new Promise((ok) => (answer = ok)));
    setBox(qc, CUSTOM, { text: "  my launch list. " });
    const going = writeOut(qc, CUSTOM, true, "", customText);
    expect(boxOf(qc, CUSTOM).at).toBe("busy");
    answer({ words: "my client can see what is done" });
    await going;
    expect(clear).toHaveBeenCalledWith("my launch list.", "");
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "ready", prompt: customText("my client can see what is done"), text: "  my launch list. " });
  });
  it("keeps the owner's own words when that fails or gives nothing", async () => {
    setBox(qc, CUSTOM, { text: "my notes" });
    vi.spyOn(api, "clearWords").mockRejectedValueOnce(new ApiError("no", 502)).mockResolvedValueOnce({ words: "" });
    await writeOut(qc, CUSTOM, true, "", customText);
    expect(boxOf(qc, CUSTOM).prompt).toBe(customText("my notes"));
    await writeOut(qc, CUSTOM, true, "", customText);
    expect(boxOf(qc, CUSTOM).prompt).toBe(customText("my notes"));
  });
  it("asks nobody where there is no door", async () => {
    const clear = vi.spyOn(api, "clearWords");
    setBox(qc, CUSTOM, { text: "my notes" });
    await writeOut(qc, CUSTOM, false, "", customText);
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "ready", prompt: customText("my notes") });
    expect(clear).not.toHaveBeenCalled();
  });
});

describe("handing it over", () => {
  it("Open Claude Code waits at once, and is back with the door's words when nothing opened", async () => {
    setBox(qc, CUSTOM, { at: "ready", prompt: "Set up." });
    const open = vi.spyOn(api, "openClaude").mockResolvedValueOnce({ status: "opened" });
    const going = openClaude(qc, CUSTOM, ["p-1"]);
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "waits", seen: ["p-1"] });
    await going;
    expect(open).toHaveBeenCalledWith("Set up.");
    expect(boxOf(qc, CUSTOM).at).toBe("waits");
    open.mockRejectedValueOnce(new ApiError("Claude Code did not open. Copy the text and paste it there.", 409));
    await openClaude(qc, CUSTOM, []);
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "ready", prompt: "Set up.", problem: "Claude Code did not open. Copy the text and paste it there." });
  });
  it("Copy goes on to wait by itself, but not when the text was changed since", async () => {
    vi.useFakeTimers();
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    setBox(qc, CUSTOM, { at: "ready", prompt: "Set up." });
    await copyText(qc, CUSTOM, ["p-1"]);
    expect(writeText).toHaveBeenCalledWith("Set up.");
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "ready", copied: true });
    vi.advanceTimersByTime(COPIED);
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "waits", seen: ["p-1"] });
    setBox(qc, CUSTOM, { at: "ready", copied: false });
    await copyText(qc, CUSTOM, []);
    setBox(qc, CUSTOM, { prompt: "Set up two.", copied: false });
    vi.advanceTimersByTime(COPIED);
    expect(boxOf(qc, CUSTOM).at).toBe("ready");
  });
  it("says how to copy by hand where the page may not", async () => {
    vi.stubGlobal("navigator", {});
    setBox(qc, CUSTOM, { at: "ready", prompt: "Set up." });
    await copyText(qc, CUSTOM, []);
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "ready", copied: false, problem: "Copy it by hand: select the text above." });
  });
});

describe("a proposal arrives", () => {
  const waits = { at: "waits" as const, text: "my list", seen: ["p-old"] };
  it("any new one ends Custom's waiting, and empties its text", () => {
    setBox(qc, CUSTOM, waits);
    arrived(qc, [p("p-old", "Older")]);
    expect(boxOf(qc, CUSTOM).at).toBe("waits");
    arrived(qc, [p("p-old", "Older"), p("p-new", "Launch list")]);
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "write", text: "" });
  });
  it("a newer one of the same resource ends its card's waiting, and only that", () => {
    const old = p("p-old", "Launch list"), next = p("p-new", "Launch list", "Notion", old.key);
    setBox(qc, proposalBox(old), { ...waits, open: true });
    setBox(qc, CUSTOM, waits);
    arrived(qc, [p("p-other", "Something")].slice(1).concat(next));
    expect(boxOf(qc, proposalBox(next))).toMatchObject({ open: false, at: "write", changed: "p-new" });
    expect(boxOf(qc, CUSTOM).at).toBe("waits");
  });
  it("one with the app's name on that app ends the waiting of its card in Import", () => {
    setBox(qc, appBox("Google Calendar"), { ...waits, open: true });
    arrived(qc, [p("p-1", "Launch list", "Google Calendar")]);
    expect(boxOf(qc, appBox("Google Calendar")).at).toBe("waits");
    const c = p("p-2", "Google Calendar", "Google Calendar");
    arrived(qc, [c]);
    expect(boxOf(qc, appBox("Google Calendar"))).toMatchObject({ open: false, at: "write" });
    expect(boxOf(qc, proposalBox(c)).changed).toBe("p-2");
  });
  it("remembers for Custom what came from it, by its resource, so that a change of it is Custom's too", () => {
    const a = p("p-1", "Google Calendar", "Google Calendar"), b = p("p-2", "Launch list");
    for (const x of [a, b]) {
      setBox(qc, CUSTOM, waits);
      arrived(qc, [x]);
    }
    expect(boxOf(qc, CUSTOM).came).toEqual([proposalBox(a), proposalBox(b)]);
    expect(boxOf(qc, CUSTOM).came).toContain(proposalBox(p("p-3", "Google Calendar", "Google Calendar", a.key)));
  });
  it("hop's own, of an app it is adding, ends no waiting", () => {
    const ours = p("p-1", "Google Calendar", "Google Calendar");
    const apps = (state: string) => qc.setQueryData(["apps"], { integrations: [{ id: "google-calendar", name: "Google Calendar", state }] });
    setBox(qc, CUSTOM, waits);
    apps("adding");
    arrived(qc, [ours]);
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "waits", text: "my list" });
    apps("offer");
    arrived(qc, [ours]);
    expect(boxOf(qc, CUSTOM).at).toBe("write");
  });
  it("from an older server, with no key and no app's name: each is its own, and nothing breaks", () => {
    const old = (id: string): ProposalCard => ({ ...p(id, "Notion"), key: undefined, server_words: undefined });
    expect(proposalBox(old("p-1"))).not.toBe(proposalBox(old("p-2")));
    setBox(qc, CUSTOM, waits);
    arrived(qc, [old("p-1")]);
    expect(boxOf(qc, CUSTOM).at).toBe("write");
  });
  it("changes nothing where nothing waits", () => {
    setBox(qc, CUSTOM, { text: "half a thou" });
    arrived(qc, [p("p-1", "Launch list")]);
    expect(boxOf(qc, CUSTOM)).toMatchObject({ at: "write", text: "half a thou" });
  });
});

describe("the chips the owner flipped", () => {
  const waits = { at: "waits" as const, seen: ["p-old"] };
  const chip = (name: string, warn = "") => ({ name, warn });
  const old = p("p-old", "Launch list"), next = p("p-new", "Launch list", "Notion", old.key);
  const own = { "see dates": false, "see names": true, "mark as done": true };

  it("hold on the draft they were flipped on", () => {
    setBox(qc, proposalBox(old), { own, of: "p-old" });
    expect(flips(boxOf(qc, proposalBox(old)), "p-old")).toEqual(own);
  });
  it("go on to the card that Change brings, but for a pick of what changes something there", () => {
    setBox(qc, proposalBox(old), { ...waits, own, of: "p-old" });
    arrived(qc, [next]);
    const b = boxOf(qc, proposalBox(next));
    expect(flips(b, "p-new", [chip("see dates"), chip("see names"), chip("mark as done", "With “Mark as done”, ...")])).toEqual({ "see dates": false, "see names": true });
    expect(flips(b, "p-new", [chip("see dates"), chip("see names", "With “See names”, ..."), chip("mark as done")])).toEqual({ "see dates": false, "mark as done": true });
    // picked again on the new card, it holds
    setBox(qc, proposalBox(next), { own: { "mark as done": true }, of: "p-new" });
    expect(flips(boxOf(qc, proposalBox(next)), "p-new", [chip("mark as done", "With ...")])).toEqual({ "mark as done": true });
  });
  it("go from an app's card in Import too, which then starts anew", () => {
    const cal = p("p-new", "Google Calendar", "Google Calendar");
    setBox(qc, appBox("Google Calendar"), { ...waits, own: { "find a free slot": false }, of: "google-calendar" });
    arrived(qc, [cal]);
    expect(flips(boxOf(qc, proposalBox(cal)), "p-new")).toEqual({ "find a free slot": false });
    expect(flips(boxOf(qc, appBox("Google Calendar")), "google-calendar")).toEqual({});
  });
  it("do not reach a newer draft that no Change here brought", () => {
    setBox(qc, proposalBox(old), { own, of: "p-old" });
    arrived(qc, [next]);
    expect(flips(boxOf(qc, proposalBox(next)), "p-new", [chip("see dates"), chip("see names")])).toEqual({});
  });
  it("are kept while no page shows the card, however long", () => {
    expect(queryClient.getQueryDefaults(["box", proposalBox(next)]).gcTime).toBe(Infinity); // in Node nothing is dropped by time
  });
});
