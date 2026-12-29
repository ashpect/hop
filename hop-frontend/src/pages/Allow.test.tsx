// The page you press Allow on when a web agent connects (design: AllowAgent):
// who asks, as whom, what it can and cannot, and where the browser goes after.
// Its answer leaves for the address the server gives. A request that has ended
// says what to do. Through the client's door the page is not used.
import type { ReactElement, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../api";
import { ApiError } from "../api/http";
import type { LocalStatus } from "../api/types";
import { renderPage } from "../lib/testPage";
import { noQuestion } from "../lib/webAgents";
import { Allow } from "./Allow";
import { SignIn } from "./SignIn";

const pressed = vi.hoisted(() => new Map<string, () => unknown>());
vi.mock("react-router-dom", async (orig) => ({ ...(await orig<typeof import("react-router-dom")>()), Navigate: ({ to }: { to: string }) => `to ${to}` }));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  const keep = <P extends { children?: ReactNode; onClick?: (e: never) => unknown }>(Button: (p: P) => ReactElement) => (p: P) => {
    pressed.set(String(p.children), () => p.onClick?.(undefined as never));
    return Button(p);
  };
  return { ...parts, MainButton: keep(parts.MainButton), StopButton: keep(parts.StopButton) };
});
afterEach(() => {
  pressed.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const me: [unknown[], unknown] = [["me"], { id: "u-maya", username: "maya", name: "Maya Iyer", email: "", timezone: "" }];
const ask = (answer: unknown, at = "/allow?request=r1") => renderPage(<Allow />, { kind: "standalone" }, [me, [["oauth-request", "r1"], answer]], at);
const claude = { name: "Claude", host: "claude.ai", local: false };
const ENDED = "hop . This request has ended. Go back to your agent and connect again.";

describe("Allow", () => {
  it("says who asks, as whom, what it can and cannot, and where you go next", () => {
    const { words, html } = ask(claude);
    expect(words).toBe("hop . Let Claude ask as you? M Signed in as Maya Iyer Not you? Sign in as someone else " +
      "It can Use your own resources, and send requests to your connections as you. It cannot Allow or deny requests, or change your rules and settings. " +
      "You can disconnect it in Devices. Next, you go back to claude.ai . Allow Deny");
    expect(html).not.toContain('class="rooms"');
  });
  it("names no host for an agent on this computer: its own name is only a claim", () => {
    expect(ask({ name: "claude.ai", host: "", local: true }).words).toContain("Next, you go back to an app on your computer .");
  });
  it("leaves for the address the server answers with, for Allow and for Deny", async () => {
    const assign = vi.fn();
    vi.stubGlobal("window", { location: { assign } });
    const allow = vi.spyOn(api, "oauthAllow").mockResolvedValue({ redirect: "https://claude.ai/cb?code=c&state=s" });
    const deny = vi.spyOn(api, "oauthDeny").mockResolvedValue({ redirect: "https://claude.ai/cb?error=access_denied&state=s" });
    ask(claude);
    pressed.get("Allow")!();
    await vi.waitFor(() => expect(assign).toHaveBeenLastCalledWith("https://claude.ai/cb?code=c&state=s"));
    expect(allow).toHaveBeenCalledWith("r1");
    expect(deny).not.toHaveBeenCalled();
    ask(claude);
    pressed.get("Deny")!();
    await vi.waitFor(() => expect(assign).toHaveBeenLastCalledWith("https://claude.ai/cb?error=access_denied&state=s"));
    expect(deny).toHaveBeenCalledWith("r1");
  });
  it("says what to do when the request is unknown, has expired, or is not there", () => {
    expect(ask(new ApiError("not found", 404)).words).toBe(ENDED);
    expect(ask(new ApiError("this request has expired", 410)).words).toBe(ENDED);
    expect(ask(claude, "/allow").words).toBe(ENDED);
    expect(ask(new ApiError("hop cannot reach the server right now.", 0)).words).toBe("hop . That did not work. hop cannot reach the server right now.");
  });
  it("keeps its question when a later read fails, and ends when Allow finds the request over", () => {
    const there = { data: claude, error: null }, off = new ApiError("hop cannot reach the server right now.", 0);
    const FAILED = { title: "That did not work.", line: "hop cannot reach the server right now." };
    const OVER = { title: "This request has ended.", line: "Go back to your agent and connect again." };
    expect(noQuestion("r1", there, there, null)).toBeNull();
    expect(noQuestion("r1", { ...there, error: off }, { ...there, error: off }, off)).toBeNull();
    expect(noQuestion("r1", { error: null }, { error: null }, null)).toBeNull(); // nothing read yet
    expect(noQuestion("r1", { error: off }, there, null)).toEqual(FAILED);
    expect(noQuestion("r1", there, { error: off }, null)).toEqual(FAILED);
    for (const status of [404, 410]) {
      expect(noQuestion("r1", there, there, new ApiError("over", status))).toEqual(OVER);
      expect(noQuestion("r1", { ...there, error: new ApiError("over", status) }, there, null)).toEqual(OVER);
    }
  });
  it("is not used through the client's door", () => {
    const status: LocalStatus = { server: "https://hop.ashpect.me", username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" }, hop_folder: "/h", agents: [] };
    expect(renderPage(<Allow />, { kind: "client", status }, [me], "/allow?request=r1").words).toBe("to /");
  });
  it("signs in someone else on the same card, with the way back", () => {
    const { words } = renderPage(<SignIn instead={{ line: "Then you choose if Claude may ask as you.", of: "Maya", back: () => {} }} />, { kind: "standalone" }, [[["google", ""], { on: true }]]);
    expect(words).toBe("hop . Sign in to hop. Then you choose if Claude may ask as you. Continue with Google or Username Password Sign in Stay as Maya");
  });
});
