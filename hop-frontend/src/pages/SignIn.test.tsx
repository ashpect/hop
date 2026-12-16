// Sign in in the Hop app before this Mac is set up (mode setup): the same
// card, which sets the Mac up, says where the hop folder goes and which
// server it signs in to, and has no Google button.
import { describe, expect, it, vi } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router-dom";
import type { SetupStatus } from "../api/types";
import { ModeContext, type Mode } from "../lib/mode";
import { setupFolder } from "../lib/server";
import { SignIn } from "./SignIn";

// Google sign in on, to see that setup leaves it out
vi.mock("../lib/sso", async (orig) => ({ ...(await orig<typeof import("../lib/sso")>()), clerkEnabled: true }));

const setup = (o: Partial<SetupStatus> = {}): Mode => ({
  kind: "setup",
  status: { app: true, setup: true, server: "https://hop.ashpect.me", username: "", hop_folder: "/Users/maya/Desktop/hop-shared",
    new_folder: "/Users/maya/Desktop/hop-shared", message: "", ...o },
});

function page(mode: Mode) {
  const html = renderToStaticMarkup(
    <ModeContext.Provider value={mode}>
      <MemoryRouter initialEntries={["/signin"]}>
        <SignIn />
      </MemoryRouter>
    </ModeContext.Provider>,
  );
  return { html, words: html.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim() };
}

describe("sign in, setting up the Hop app", () => {
  it("says that signing in sets this Mac up, where its hop folder is, and which server", () => {
    const { words } = page(setup());
    expect(words).toContain("Welcome to hop.");
    expect(words).toContain("Sign in to set hop up on this Mac.");
    expect(words).toContain("This Mac becomes one of your devices, with its hop folder at ~/Desktop/hop-shared . Nothing is shared until you switch it on.");
    expect(words).toContain("On hop.ashpect.me Use another server");
    expect(words).toContain("New here? Make an account");
  });
  it("names the kept server, and a folder outside the home folder as it is", () => {
    const { words, html } = page(setup({ server: "http://192.168.1.20:3931", username: "maya", hop_folder: "/Volumes/Shared/hop" }));
    expect(html).toContain('value="maya"');
    expect(words).toContain("On 192.168.1.20:3931");
    expect(words).toContain("hop folder at /Volumes/Shared/hop .");
  });
  it("offers the folder of before to the same account only", () => {
    const s: SetupStatus = { app: true, setup: true, server: "https://hop.ashpect.me", username: "maya", hop_folder: "/d/hop", new_folder: "/d/hop-shared", message: "" };
    expect(setupFolder(s, " maya ", s.server, false)).toBe("/d/hop");
    expect(setupFolder(s, "Maya", s.server, false)).toBe("/d/hop");
    expect(setupFolder(s, "nina", s.server, false)).toBe("/d/hop-shared");
    expect(setupFolder(s, "maya", "https://hop.example.com", false)).toBe("/d/hop-shared");
    expect(setupFolder(s, "maya", s.server, true)).toBe("/d/hop-shared");
  });
  it("says why it asks again when the device was removed", () => {
    const said = "This device was removed, or its sign in ended. Sign in again.";
    expect(page(setup({ message: said })).words).toContain(said);
    expect(page(setup()).html).not.toContain("say-amber");
  });
  it("has no Google button, which the app on its own has", () => {
    expect(page(setup()).html).not.toContain('class="or"');
    expect(page({ kind: "standalone" }).html).toContain('class="or"');
    expect(page({ kind: "standalone" }).words).not.toContain("hop folder");
  });
});
