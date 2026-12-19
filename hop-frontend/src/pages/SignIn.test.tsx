// Setting up the Hop app, steps 1 to 4 (design: Main, OnbFolder, OnbAgent,
// OnbReady), and sign in on its own: the same card, which in setup has its
// step and Another server. "Continue with Google" shows only when the server
// says Google sign in is on. ("hop ." is the logo's own dot: the words keep a
// space where a tag was.)
import { afterEach, describe, expect, it, vi } from "vitest";
import type { LocalStatus, ServerChange, SetupStatus } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { SignIn } from "./SignIn";
import { GooglePassword, GoogleUsername } from "./GoogleSteps";
import { AgentStep, ReadyStep, Welcome } from "./Welcome";
import privacy from "../../public/privacy.html?raw";

const SERVER = "https://hop.ashpect.me";
const setup = (o: Partial<SetupStatus> = {}): Mode => ({
  kind: "setup", status: { app: true, setup: true, server: SERVER, username: "", message: "", ...o },
});
const local = (o: Partial<LocalStatus> = {}): LocalStatus => ({
  server: "https://hop.ashpect.me", username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" },
  hop_folder: "/Users/maya/Desktop/hop-shared", agents: [{ id: "claude-code", name: "Claude Code", found: true, connected: false }], app: true, welcome: true, ...o,
});
const client = (l = local()): Mode => ({ kind: "client", status: l });
// what the server said about Google sign in, for the card's server ("" on its own)
const google = (server: string, on: boolean): [unknown[], unknown] => [["google", server], { on }];

describe("step 1, sign in", () => {
  it("says that signing in sets this Mac up, with another server a click away", () => {
    const { words, html } = renderPage(<SignIn />, setup());
    expect(words).toBe("hop . Step 1 of 4 Welcome to hop. Sign in to set hop up on this Mac. Username Password Sign in Make an account Another server Privacy");
    expect(html).not.toContain('class="or"');
    expect(html).not.toContain("hop folder");
    expect(renderPage(<SignIn />, setup(), [google(SERVER, false)]).words).not.toContain("Google");
  });
  it("has Continue with Google above the form when the card's server says it is on", () => {
    const { words, html } = renderPage(<SignIn />, setup(), [google(SERVER, true)]);
    expect(words).toBe("hop . Step 1 of 4 Welcome to hop. Sign in to set hop up on this Mac. Continue with Google or Username Password Sign in Make an account Another server Privacy");
    expect(html).toContain('class="or"');
    // another server's answer is not this one's
    expect(renderPage(<SignIn />, setup(), [google("https://other.example", true)]).words).not.toContain("Google");
  });
  it("welcomes back someone who comes back, with no steps, the account of before in the username, and why it asks again", () => {
    const said = "This device was removed, or its sign in ended. Sign in again.";
    const { words, html } = renderPage(<SignIn />, setup({ username: "maya", message: said }));
    expect(html).toContain('value="maya"');
    expect(words).toBe(`hop . Welcome back. Sign in to use hop on this Mac. ${said} Username Password Sign in Make an account Another server Privacy`);
    expect(renderPage(<SignIn />, setup()).html).not.toContain("say-amber");
  });
});

describe("step 1, Google in the browser", () => {
  const waiting: ServerChange = { state: "waiting", server: SERVER, verify_url: `${SERVER}/device?code=HOP-7F3KQZ&with=google`, user_code: "HOP-7F3KQZ" };
  it("says to finish in the browser, with the code to approve, the sign in page and Stop waiting", () => {
    const { words, html } = renderPage(<SignIn />, setup({ browser: waiting }), [google(SERVER, true)]);
    expect(words).toBe(`hop . Step 1 of 4 Finish in your browser. Sign in to ${SERVER} in the browser that opened. Approve only the code HOP-7F3KQZ . Open the sign in page Stop waiting`);
    expect(html).toContain('<span class="mono">HOP-7F3KQZ</span>');
    expect(html).toContain(`href="${SERVER}/device?code=HOP-7F3KQZ&amp;with=google" target="_blank" rel="noreferrer"`);
    expect(renderPage(<SignIn />, setup({ username: "maya", browser: waiting })).words).not.toContain("Step");
  });
  it("shows the card again with why it failed, where the door's reason goes", () => {
    const message = "Nobody approved this Mac in time. Try again.";
    const { words, html } = renderPage(<SignIn />, setup({ browser: { state: "failed", server: SERVER, message } }), [google(SERVER, true)]);
    expect(words).toBe(`hop . Step 1 of 4 Welcome to hop. Sign in to set hop up on this Mac. ${message} Continue with Google or Username Password Sign in Make an account Another server Privacy`);
    expect(html).toContain(`<div class="say-amber" role="status">${message}</div>`);
  });
});

describe("after Google, on its own", () => {
  const send = async () => {};
  it("a new person picks a username, filled in with the suggestion", () => {
    const { words, html } = renderPage(<GoogleUsername email="maya@gmail.com" suggestion="maya" send={send} back={() => {}} />, { kind: "standalone" });
    expect(words).toBe("hop . Pick your username. Google told hop who you are: maya@gmail.com. Your username is how other people find you on hop. " +
      "Username 3 to 32 characters, starting with a letter. Lowercase letters, numbers, hyphen and underscore. Make my account Back to sign in");
    expect(html).toContain('id="gs-user"');
    expect(html).toContain('value="maya"');
    expect(html).not.toContain("Step");
    // with no suggestion, nothing to make yet
    expect(renderPage(<GoogleUsername email="1234@x.org" suggestion="" send={send} back={() => {}} />, { kind: "standalone" }).html)
      .toMatch(/<button type="submit" class="btn btn-main " disabled="">Make my account/);
  });
  it("the email of an account made with a password asks for its password once", () => {
    const { words, html } = renderPage(<GooglePassword email="maya@gmail.com" username="maya" send={send} back={() => {}} />, { kind: "standalone" });
    expect(words).toBe("hop . You have an account. maya@gmail.com is the email of the hop account maya. Type its password once. " +
      "After that, Continue with Google signs you in to it. Password Sign in Back to sign in");
    // the username, hidden, for a password manager; then the password
    expect(html).toContain('<input type="text" autoComplete="username" readOnly="" hidden="" value="maya"/>');
    expect(html).toContain('<input id="gs-pass" class="input" type="password" autoComplete="current-password"');
  });
});

describe("sign in on its own", () => {
  it("has Google first when the server says it is on, with no steps", () => {
    const { words, html } = renderPage(<SignIn />, { kind: "standalone" }, [google("", true)]);
    expect(words).toContain("Welcome back. Sign in to answer what waits on you.");
    expect(words).toContain("Continue with Google or Username Password Sign in New here? Make an account");
    expect(html).toContain('class="or"');
    expect(words).not.toContain("Step");
    expect(words).not.toContain("Another server");
  });
  it("is today's card when Google is off", () => {
    for (const data of [[google("", false)], []]) {
      const { words, html } = renderPage(<SignIn />, { kind: "standalone" }, data);
      expect(words).toBe("hop . Welcome back. Sign in to answer what waits on you. Username Password Sign in New here? Make an account Privacy");
      expect(html).not.toContain('class="or"');
    }
  });
  it("links the privacy page in a tab of its own; the page runs no script and loads nothing from another site", () => {
    const link = '<a class="step-foot" href="/privacy.html" target="_blank" rel="noreferrer">Privacy</a>';
    expect(renderPage(<SignIn />, { kind: "standalone" }).html).toContain(link);
    expect(renderPage(<SignIn />, setup()).html).toContain(link);
    expect(privacy).toContain("<h1>Privacy</h1>");
    expect(privacy).not.toMatch(/<script|@import|url\(|\u2014/i);
    for (const a of privacy.match(/https?:\/\/[^"'\s<]+/g) ?? []) expect(a).toMatch(/^https:\/\/github\.com\/ashpect\/hop\//);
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
