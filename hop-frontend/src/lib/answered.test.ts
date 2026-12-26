// The owner's answer on a proposal's card: Add sends the picks, and the x sends
// its deny only when the time for Undo ends or the page is left.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { makeWorld } from "../api/fixtures";
import { ApiError } from "../api/http";
import type { ProposalResponse } from "../api/types";
import { UNDO, approve, leave, reject, undoReject } from "./answered";

const said = vi.hoisted(() => [] as string[]);
vi.mock("../components/Toast", () => ({ toast: (msg: string) => said.push(msg) }));

let qc: QueryClient;
let decide: ReturnType<typeof vi.spyOn>;
beforeEach(() => {
  vi.useFakeTimers();
  qc = new QueryClient();
  decide = vi.spyOn(api, "decideProposal").mockResolvedValue({} as ProposalResponse);
});
afterEach(() => {
  leave(qc);
  said.length = 0;
  vi.restoreAllMocks();
  vi.useRealTimers();
});
const rejected = () => qc.getQueryData(["rejected"]);

describe("the x", () => {
  it("sends the deny after 6 seconds, once", async () => {
    reject(qc, "p-1");
    expect(rejected()).toEqual({ "p-1": "undo" });
    await vi.advanceTimersByTimeAsync(UNDO - 1);
    expect(decide).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(decide.mock.calls).toEqual([["p-1", "deny"]]);
    expect(rejected()).toEqual({ "p-1": "sent" }); // no Undo any more
    leave(qc);
    expect(decide).toHaveBeenCalledTimes(1);
    expect(UNDO).toBe(6000);
  });
  it("Undo sends nothing, then or when the page is left", async () => {
    reject(qc, "p-1");
    undoReject(qc, "p-1");
    expect(rejected()).toEqual({ "p-1": undefined });
    leave(qc);
    await vi.advanceTimersByTimeAsync(UNDO * 2);
    expect(decide).not.toHaveBeenCalled();
  });
  it("is sent at once when the page is left", () => {
    reject(qc, "p-1");
    reject(qc, "p-2");
    leave(qc);
    expect(decide.mock.calls).toEqual([["p-1", "deny"], ["p-2", "deny"]]);
  });
  it("brings the card back, and says why, when the deny does not arrive", async () => {
    decide.mockRejectedValueOnce(new ApiError("hop cannot reach the server right now.", 0));
    reject(qc, "p-1");
    await vi.advanceTimersByTimeAsync(UNDO);
    expect(rejected()).toEqual({ "p-1": undefined });
    expect(said).toEqual(["hop cannot reach the server right now."]);
  });
});

describe("Add on a proposal", () => {
  const card = async () => (await makeWorld().api.waiting()).proposals![0];
  it("approves it with the picks, and keeps it until its resource shows and the page is left", async () => {
    const p = await card();
    await approve(qc, p, ["read my project page"]);
    expect(decide.mock.calls).toEqual([[p.id, "approve", ["read my project page"]]]);
    leave(qc);
    expect(qc.getQueryData(["approved"])).toEqual([p]); // still being set up
    qc.setQueryData(["resources"], { resources: [{ setup: { proposal_id: p.id } }] });
    leave(qc);
    expect(qc.getQueryData(["approved"])).toEqual([]);
  });
  it("lets one go that never shows, and at once when a newer one of the same resource is added", async () => {
    const p = await card();
    await approve(qc, p, ["read my project page"]);
    qc.setQueryData(["proposal", p.id], { decided_at: new Date().toISOString() });
    leave(qc);
    expect(qc.getQueryData(["approved"])).toEqual([p]);
    const newer = { ...p, id: "p-newer" }, other = { ...p, id: "p-other", key: ".custom-other" };
    await approve(qc, newer, ["read my project page"]);
    await approve(qc, other, ["read my project page"]);
    expect(qc.getQueryData(["approved"])).toEqual([newer, other]);
    qc.setQueryData(["proposal", newer.id], { decided_at: new Date(Date.now() - 121_000).toISOString() });
    leave(qc);
    expect(qc.getQueryData(["approved"])).toEqual([other]);
  });
  it("looks at the apps once more when this Mac's client has heard of it", async () => {
    const again = vi.spyOn(qc, "invalidateQueries");
    await approve(qc, await card(), ["read my project page"]);
    again.mockClear();
    await vi.advanceTimersByTimeAsync(4000);
    expect(again.mock.calls).toEqual([[{ queryKey: ["apps"] }]]);
  });
  it("keeps nothing when the server refuses", async () => {
    decide.mockRejectedValueOnce(new ApiError("this proposal is no longer waiting", 409));
    await expect(approve(qc, await card(), ["x"])).rejects.toThrow("this proposal is no longer waiting");
    expect(qc.getQueryData(["approved"])).toBeUndefined();
  });
});
