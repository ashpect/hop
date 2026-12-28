// "Add a device or an agent.": Ashish's own words, letter by letter (design:
// DeviceAdd and its states), with the server's own address in the prompt, the
// links and what is copied. A page rendered to markup has no clicks: Copy keeps
// its onClick by its words (as in Pressed.test.tsx).
import type { ReactElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../api";
import type { LocalStatus, WebAgent } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { ApiError } from "../api/http";
import { useWebAgents } from "../lib/queries";
import { cameSince, thereBefore } from "../lib/webAgents";
import { CameLine, DeviceAdd, DeviceCard, WebAgentCard } from "./DeviceAdd";

const pressed = vi.hoisted(() => ({ said: [] as string[], on: new Map<string, () => void>() }));
vi.mock("../lib/queries", async (orig) => {
  const q = await orig<typeof import("../lib/queries")>();
  return { ...q, useWebAgents: vi.fn(q.useWebAgents) };
});
vi.mock("../components/Toast", () => ({ toast: (msg: string) => pressed.said.push(msg) }));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  type P = Parameters<typeof parts.MainButton>[0];
  const keep = (Button: (p: P) => ReactElement) => (p: P) => {
    pressed.on.set(String((p.children as ReactElement<{ children: string }>).props.children), () => p.onClick?.(undefined as never));
    return Button(p);
  };
  return { ...parts, MainButton: keep(parts.MainButton), SecondButton: keep(parts.SecondButton) };
});

const SERVER = "https://hop.example.com";
const status: LocalStatus = { server: SERVER, username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" }, hop_folder: "/h", agents: [], app: true };
const client: Mode = { kind: "client", status };
const me: [unknown[], unknown] = [["me"], { id: "u-maya", username: "maya", name: "Maya Iyer", email: "", timezone: "" }];
const page = (mode: Mode = client) => renderPage(<DeviceAdd />, mode, [me]);
const agent = (name: string, id = name): WebAgent => ({ id, name, host: "claude.ai", local: false, created_at: "2026-12-28T09:00:00Z", last_asked_at: null });

const PROMPT = (server: string) => `Set up hop for me. Follow the instructions at ${server}/connect.txt to add the hop MCP server, so you can send requests to other people's agents on my behalf. I'll approve the sign in from my browser.`;

afterEach(() => {
  pressed.said.length = 0;
  pressed.on.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("Add a device or an agent", () => {
  it("says this, and no Mac for what is being added", () => {
    const { words, html } = page();
    expect(words.replaceAll("&#x27;", "'").replace(/ ?\/ /g, "/")).toBe("Devices Add a device or an agent. " +
      "A device Sets up hop client and connects to agent on device. Hop in, Hop out available. macOS Windows Phone " +
      "1 Get Hop on it macOS 14 or newer Download for macOS Copy the link " +
      "Or paste this in Terminal there. curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install.sh | sh Copy " +
      "2 Sign in as Maya The same account. Nothing to copy, no code to type. " +
      "Web Agent Agents which can not serve any resources. No hop in, hop out available. Do this if you want to just use your agent to get other's access. " +
      `Set up hop for me. Follow the instructions at ${SERVER}/connect.txt to add the hop MCP server, so you can send requests to other people's agents on my behalf. I'll approve the sign in from my browser. ` +
      "Copy prompt See what it reads Give it to Claude, ChatGPT or any other agent.");
    expect(words).not.toMatch(/\bMac\b/);
    expect(html).toContain(`href="${SERVER}/download" target="_blank"`);
    expect(html).toContain(`href="${SERVER}/connect.txt" target="_blank"`);
  });
  it("on the website the address is the page's own", () => {
    vi.stubGlobal("window", { location: { origin: "https://hop.other.example" } });
    vi.stubEnv("VITE_API_BASE", "");
    const { html } = page({ kind: "standalone" });
    vi.unstubAllEnvs();
    expect(html).toContain('href="https://hop.other.example/download"');
    expect(html).toContain("https://hop.other.example/<wbr/>connect.txt");
  });
  it("Windows and Phone only say that they come, and hide the steps", () => {
    for (const os of ["Windows", "Phone"]) {
      const { words, html } = renderPage(<DeviceCard server={SERVER} first={os} />, client, [me]);
      expect(words).toContain("Coming soon.");
      expect(html).toContain('<ol style="visibility:hidden">');
      expect(html).toContain(`aria-selected="true" class="tab">${os}<`);
    }
    expect(page().words).not.toContain("Coming soon.");
  });
});

describe("Copy", () => {
  it("copies the prompt in one line, the download page and the Terminal line, and the sample world hears of the prompt", () => {
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const heard = vi.spyOn(api, "promptCopied");
    page();
    pressed.on.get("Copy the link")!();
    pressed.on.get("Copy")!();
    expect(heard).not.toHaveBeenCalled();
    pressed.on.get("Copy prompt")!();
    expect(writeText.mock.calls.map(([t]) => t)).toEqual([`${SERVER}/download`,
      "curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install.sh | sh", PROMPT(SERVER)]);
    expect(heard).toHaveBeenCalledOnce();
    expect(pressed.said).toEqual([]);
  });
  it("says the text to copy by hand where a page has no clipboard, or may not use it", async () => {
    vi.stubGlobal("navigator", {});
    page();
    pressed.on.get("Copy prompt")!();
    expect(pressed.said).toEqual(["Copy it by hand: " + PROMPT(SERVER)]);
    vi.stubGlobal("navigator", { clipboard: { writeText: async () => { throw new Error("denied"); } } });
    pressed.on.get("Copy the link")!();
    await vi.waitFor(() => expect(pressed.said[1]).toBe(`Copy it by hand: ${SERVER}/download`));
  });
});

describe("the line under the prompt", () => {
  const line = (came: WebAgent[], waiting = true) => renderPage(<CameLine came={came} waiting={waiting} />, client);
  it("is at rest, then waits, then says who came and what is next", () => {
    expect(line([], false).words).toBe("Give it to Claude, ChatGPT or any other agent.");
    expect(line([]).words).toBe("Waiting for your agent to connect.");
    const one = line([agent("Claude")]);
    expect(one.words).toBe("Claude is connected. Connect a person");
    expect(one.html).toContain('href="/people"');
    const two = line([agent("Claude"), agent("ChatGPT")]);
    expect(two.words).toBe("Claude and ChatGPT are connected. See them in Devices");
    expect(two.html).toContain('href="/devices"');
    expect(line([agent("Claude"), agent("ChatGPT"), agent("Codex")]).words).toBe("3 agents are connected. See them in Devices");
    expect(line([agent("Claude", "1"), agent("Claude", "2")]).words).toBe("2 agents are connected. See them in Devices");
  });
  it("waits from the copy on, looking every 3 seconds, and not on an older server, which has no list", () => {
    const card = (was: boolean, list: unknown) => renderPage(<WebAgentCard server={SERVER} was={was} />, client, [[["web-agents"], list]]).words;
    expect(card(false, { agents: [] })).toContain("Give it to Claude, ChatGPT or any other agent.");
    expect(useWebAgents).toHaveBeenLastCalledWith(undefined);
    expect(card(true, { agents: [] })).toContain("Waiting for your agent to connect.");
    expect(useWebAgents).toHaveBeenLastCalledWith(3000);
    expect(card(true, new ApiError("404 page not found", 404))).toContain("Give it to Claude, ChatGPT or any other agent.");
  });
  it("counts only who came since the page opened", () => {
    const claude = agent("Claude"), now = [claude, agent("ChatGPT")];
    const before = thereBefore(null, true, [claude]);
    expect(cameSince(before, now).map((a) => a.name)).toEqual(["ChatGPT"]);
    expect(thereBefore(before, true, now)).toBe(before); // only the first list says who was there
    expect(cameSince([], now)).toHaveLength(2);
    // a list kept from another page is not one: whoever came since would be taken for someone who was there
    expect(thereBefore(null, false, now)).toBeNull();
    expect(thereBefore(null, true, undefined)).toBeNull(); // an older server, with no list
    expect(cameSince(null, now)).toEqual([]);
    expect(cameSince([], undefined)).toEqual([]);
  });
  it("counts one that was disconnected and connected again: the same id, since a later moment", () => {
    const before = thereBefore(null, true, [agent("Codex")]);
    expect(cameSince(before, [agent("Codex")])).toEqual([]);
    expect(cameSince(before, [{ ...agent("Codex"), created_at: "2026-12-28T09:05:00Z" }])).toHaveLength(1);
  });
});
