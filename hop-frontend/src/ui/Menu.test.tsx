// The account menu under the owner's mark (design: IconMenu) in each mode:
// Settings, Open hop folder with a door, How hop works, and Sign out in the
// Hop app (asked about first) and on its own, not with hop run.
import { describe, expect, it } from "vitest";
import type { LocalStatus } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { AccountMenu, Menu, SignOutAsk } from "./Menu";

const me = { id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", timezone: "UTC" };
const status = (app: boolean): LocalStatus => ({
  server: "https://hop.ashpect.me", username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" },
  hop_folder: "/Users/maya/Desktop/hop-shared", agents: [], ...(app && { app: true as const }),
});
const menu = (mode: Mode, local?: LocalStatus) =>
  renderPage(<AccountMenu me={me} onDone={() => {}} />, mode, local ? [[["local"], local]] : []);

describe("the account menu", () => {
  it("in the Hop app: everything, Sign out last", () => {
    const { words, html } = menu({ kind: "client", status: status(true) }, status(true));
    expect(words).toBe("Maya Iyer maya Settings Open hop folder How hop works Sign out");
    expect(html).toContain('href="/settings"');
    expect(html).toContain('href="/learn/hop"');
  });
  it("in the Hop app, before the door's status is read: Sign out is there at once", () => {
    expect(menu({ kind: "client", status: status(true) }).words).toBe("Maya Iyer maya Settings Open hop folder How hop works Sign out");
  });
  it("Sign out asks in place: a group named by its question, with the focus on Stay", () => {
    const { html, words } = renderPage(<SignOutAsk out={{ busy: false, go: () => {} }} onStay={() => {}} className="acct-out" />, { kind: "standalone" });
    expect(words).toBe("Sign out on this Mac? What lives here can’t be reached until you sign in again. Nothing is deleted. Sign out Stay");
    expect(html).toContain('<div role="group" aria-label="Sign out on this Mac?" class="acct-out">');
    expect(html).toContain('autofocus="">Stay</button>');
  });
  it("with hop run: no Sign out", () => {
    expect(menu({ kind: "client", status: status(false) }, status(false)).words).toBe("Maya Iyer maya Settings Open hop folder How hop works");
  });
  it("on its own: no hop folder to open, and Sign out", () => {
    expect(menu({ kind: "standalone" }).words).toBe("Maya Iyer maya Settings How hop works Sign out");
  });
  it("the mark is a button that says whose account it opens", () => {
    const { html } = renderPage(<Menu />, { kind: "standalone" }, [[["me"], me]]);
    expect(html).toContain('aria-label="Maya, your account" aria-expanded="false"');
  });
});
