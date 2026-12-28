// The web agents under the devices (design: Devices): only when there is one,
// oldest first, each with where it runs, since when, and Disconnect, which asks
// once in its row. An older server has no list of them: the room is as before.
import type { ReactElement } from "react";
import { describe, expect, it, vi } from "vitest";
import { api } from "../api";
import { ApiError } from "../api/http";
import { makeWorld } from "../api/fixtures";
import type { WebAgent } from "../api/types";
import { iso } from "../lib/time";
import { renderPage } from "../lib/testPage";
import { Devices, WebAgentRow } from "./Devices";

const pressed = vi.hoisted(() => ({ said: [] as string[], disconnect: () => {} }));
vi.mock("../components/Toast", () => ({ toast: (msg: string) => pressed.said.push(msg) }));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  // a page rendered to markup has no clicks: the red Disconnect keeps its onClick
  const StopButton = (p: Parameters<typeof parts.StopButton>[0]): ReactElement => {
    pressed.disconnect = () => p.onClick?.(undefined as never);
    return parts.StopButton(p);
  };
  return { ...parts, StopButton };
});

const world = makeWorld().api;
const { devices } = await world.devices();
const room = (agents: unknown, list = devices) => renderPage(<Devices />, { kind: "fixtures" }, [[["devices"], { devices: list }], [["web-agents"], agents]]);
const ADD = "Add a device or an agent A device with Hop, or a web agent that only asks.";

describe("the web agents in Devices", () => {
  it("are under the devices, as the server knows them", async () => {
    const { words, html } = room(await world.webAgents());
    expect(words).toContain("Web agents C Claude claude.ai · connected 3 days ago Asks only Last asked 2 hours ago Disconnect " +
      `C ChatGPT chatgpt.com · connected today Asks only Not asked yet Disconnect ${ADD}`);
    expect(html.indexOf("Your devices.")).toBeLessThan(html.indexOf("Web agents"));
  });
  it("have no section when there is none, nor on an older server", () => {
    for (const none of [{ agents: [] }, new ApiError("404 page not found", 404)]) {
      const { words } = room(none);
      expect(words).toContain("MacBook");
      expect(words).not.toContain("Web agents");
      expect(words.endsWith(ADD)).toBe(true);
    }
  });
  it("show with no device too", async () => {
    expect(room(await world.webAgents(), []).words).toMatch(/^Your devices\. No device has joined yet\. Web agents C Claude /);
  });
  const now = Date.now();
  const codex: WebAgent = { id: "w9", name: "Codex", host: "", local: true, created_at: iso(now), last_asked_at: iso(now - 60_000) };
  it("say that one runs on your computer when it has no host", () => {
    expect(renderPage(<WebAgentRow a={codex} now={now} />, { kind: "fixtures" }).words).toBe("C Codex on your computer · connected today Asks only Last asked 1 minute ago Disconnect");
  });
  it("ask once before they are disconnected", () => {
    expect(renderPage(<WebAgentRow a={codex} now={now} asks />, { kind: "fixtures" }).words)
      .toBe("C Codex on your computer · connected today Disconnect Codex? It cannot ask as you any more. Disconnect Keep");
  });
  it("are disconnected by the second click, and it says so", async () => {
    const cut = vi.spyOn(api, "disconnectWebAgent").mockResolvedValue({ status: "disconnected" });
    renderPage(<WebAgentRow a={codex} now={now} asks />, { kind: "fixtures" });
    pressed.disconnect();
    await vi.waitFor(() => expect(pressed.said).toEqual(["Codex is disconnected."]));
    expect(cut).toHaveBeenCalledWith("w9");
  });
});
