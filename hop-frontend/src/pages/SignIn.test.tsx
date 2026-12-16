// Setting up the Hop app, steps 1 to 4 (design: Main, OnbFolder, OnbAgent,
// OnbReady), and sign in on its own: the same card, which in setup has its
// step, no Google button, and Another server.
import { afterEach, describe, expect, it, vi } from "vitest";
import type { LocalStatus, SetupStatus } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { SignIn } from "./SignIn";
import { AgentStep, ReadyStep, Welcome } from "./Welcome";

// Google sign in on, to see that setup leaves it out. ("hop ." is the logo's
// own dot: the words keep a space where a tag was.)
vi.mock("../lib/sso", async (orig) => ({ ...(await orig<typeof import("../lib/sso")>()), clerkEnabled: true }));

const setup = (o: Partial<SetupStatus> = {}): Mode => ({
  kind: "setup", status: { app: true, setup: true, server: "https://hop.ashpect.me", username: "", message: "", ...o },
});
const local = (o: Partial<LocalStatus> = {}): LocalStatus => ({
  server: "https://hop.ashpect.me", username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" },
  hop_folder: "/Users/maya/Desktop/hop-shared", agents: [{ id: "claude-code", name: "Claude Code", found: true, connected: false }], app: true, welcome: true, ...o,
});
const client = (l = local()): Mode => ({ kind: "client", status: l });

describe("step 1, sign in", () => {
  it("says that signing in sets this Mac up, with no Google button and another server a click away", () => {
    const { words, html } = renderPage(<SignIn />, setup());
    expect(words).toBe("hop . Step 1 of 4 Welcome to hop. Sign in to set hop up on this Mac. Username Password Sign in Make an account Another server");
    expect(html).not.toContain('class="or"');
    expect(html).not.toContain("hop folder");
  });
  it("welcomes back someone who comes back, with no steps, the account of before in the username, and why it asks again", () => {
    const said = "This device was removed, or its sign in ended. Sign in again.";
    const { words, html } = renderPage(<SignIn />, setup({ username: "maya", message: said }));
    expect(html).toContain('value="maya"');
    expect(words).toBe(`hop . Welcome back. Sign in to use hop on this Mac. ${said} Username Password Sign in Make an account Another server`);
    expect(renderPage(<SignIn />, setup()).html).not.toContain("say-amber");
  });
});

describe("step 2, the hop folder", () => {
  it("shows where the folder goes, and Use this folder", () => {
    const { words } = renderPage(<SignIn />, setup({ step: "folder", username: "maya", hop_folder: "/Users/maya/Desktop/hop-shared" }));
    expect(words).toBe("hop . Step 2 of 4 Your hop folder. The default folder for your shared files and resources. You can move it later in Settings. hop-shared ~/Desktop/hop-shared Use this folder");
  });
  it("says why no folder can be taken", () => {
    const said = "macOS keeps hop out of the Desktop.";
    const { words } = renderPage(<SignIn />, setup({ step: "folder", hop_folder: "", message: said }));
    expect(words).toContain(said);
    expect(words).not.toContain("~/");
  });
});

describe("sign in on its own", () => {
  it("keeps its own words and Google, with no steps", () => {
    const { words, html } = renderPage(<SignIn />, { kind: "standalone" });
    expect(words).toContain("Welcome back. Sign in to answer what waits on you.");
    expect(words).toContain("Sign in New here? Make an account");
    expect(html).toContain('class="or"');
    expect(words).not.toContain("Step");
    expect(words).not.toContain("Another server");
  });
});

describe("step 3, connect your agent", () => {
  const step = (l: LocalStatus) => renderPage(<AgentStep local={l} onNext={() => {}} />, client(l)).words;
  it("connects Claude Code only; the others come later; Not now, and no Back", () => {
    expect(step(local())).toBe("hop . Step 3 of 4 Connect your agent. It sends your requests, and answers the ones you allow. " +
      "Claude Code found on this Mac Connect Hermes coming later Codex coming later OpenClaw coming later Not now");
  });
  it("once connected: Undo, and Continue", () => {
    const words = step(local({ agents: [{ id: "claude-code", name: "Claude Code", found: true, connected: true }] }));
    expect(words).toContain("Claude Code found on this Mac Connected Undo");
    expect(words.endsWith("Continue")).toBe(true);
    expect(renderPage(<AgentStep local={local({ agents: [{ id: "claude-code", name: "Claude Code", found: true, connected: true }] })} onNext={() => {}} />, client()).html)
      .toContain('autofocus="">Continue</button>'); // Connect gives way to it
  });
  it("Claude Code not found: no button", () => {
    const words = step(local({ agents: [{ id: "claude-code", name: "Claude Code", found: false, connected: false }] }));
    expect(words).toContain("Claude Code not found on this Mac Hermes");
  });
  it("is only there with a door", () => {
    expect(renderPage(<Welcome />, { kind: "standalone" }).html).toBe("");
    expect(renderPage(<Welcome />, client(), [[["local"], local()]]).words).toContain("Step 3 of 4");
  });
  it("says why, when the door's status cannot be read", () => {
    expect(renderPage(<Welcome />, client(), [[["local"], new Error("hop cannot reach the client on this Mac.")]]).words).toBe("hop . hop cannot reach the client on this Mac.");
  });
});

describe("step 4, you're set", () => {
  afterEach(() => vi.unstubAllGlobals());
  const ready = (l: LocalStatus, login?: object) => renderPage(<ReadyStep local={l} />, client(l), login ? [[["login"], login]] : []);
  it("ticks what is set; with no agent, says so with no tick; no login switch outside the Hop app", () => {
    const on = local({ agents: [{ id: "claude-code", name: "Claude Code", found: true, connected: true }] });
    expect(ready(on).words).toBe("hop . Step 4 of 4 You’re set. hop stays in your menu bar, also when you close the window. " +
      "Signed in maya Your hop folder hop-shared Your agent Claude Code Open hop");
    expect(ready(on).html.match(/M5 12\.5l4\.5 4\.5L19 7\.5/g)).toHaveLength(3);
    const off = ready(local());
    expect(off.words).toContain("Your agent connect it later on your device’s page Not connected");
    expect(off.html.match(/M5 12\.5l4\.5 4\.5L19 7\.5/g)).toHaveLength(2);
    expect(off.words).not.toContain("log in");
    expect(off.html).toContain('autofocus="">Open hop</button>'); // in place of Continue, which took the focus
  });
  it("in the Hop app: the login switch, off and greyed out when Hop is not in Applications", () => {
    vi.stubGlobal("webkit", { messageHandlers: { hopAsk: { postMessage: async () => ({}) } } });
    const yes = ready(local(), { on: true, can: true, version: "1.0.107" });
    expect(yes.words).toContain("Open Hop when you log in So your things can be reached.");
    expect(yes.html).toContain('role="switch" aria-checked="true"');
    const no = ready(local(), { on: true, can: false, version: "1.0.107" });
    expect(no.words).toContain("Open Hop when you log in Move Hop to your Applications folder first.");
    expect(no.html).toMatch(/role="switch" aria-checked="false" aria-label="Open Hop when you log in" class="switch" disabled=""/);
  });
});
