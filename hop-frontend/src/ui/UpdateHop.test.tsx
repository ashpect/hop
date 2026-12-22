// Update Hop: at the lower right of the Hop app's window, on every page of it,
// when the client has seen a newer Hop and Hop is in an Applications folder;
// never in the menu bar popover, on the website, or for a Hop as new.
import type { ReactElement, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { LocalStatus, SetupStatus } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { latestEvery, newer, startUpdate, updateLine } from "../lib/update";
import { AppRoutes } from "../router";
import css from "./hop.css?raw";
import { UpdateHop } from "./UpdateHop";

// A page rendered to markup has no clicks, so the Main button keeps its onClick by its words (as in Pressed.test.tsx).
const on = vi.hoisted(() => new Map<string, () => unknown>());
vi.mock("./parts", async (orig) => {
  const parts = await orig<typeof import("./parts")>();
  type P = Parameters<typeof parts.MainButton>[0] & { children?: ReactNode };
  const MainButton = (p: P) => {
    on.set(String(p.children), () => p.onClick?.(undefined as never));
    return parts.MainButton(p);
  };
  return { ...parts, MainButton };
});

const local = (o: Partial<LocalStatus> = {}): LocalStatus => ({
  server: "https://hop.ashpect.me", username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" },
  hop_folder: "/Users/maya/Desktop/hop-shared", agents: [], app: true, latest: "1.0.210", ...o,
});
const client = (l = local()): Mode => ({ kind: "client", status: l });
const login = (o: object = {}) => ({ on: true, can: true, version: "1.0.209", ...o });
// the Hop app's shell, answering every ask with what postMessage gives
const shell = (postMessage: (m: unknown) => Promise<unknown> = async () => ({})) =>
  vi.stubGlobal("webkit", { messageHandlers: { hopAsk: { postMessage } } });
const box = (at: string, o: { latest?: LocalStatus | object; login?: object; el?: ReactElement; mode?: Mode } = {}) =>
  renderPage(o.el ?? <UpdateHop />, o.mode ?? client(), [[["latest"], o.latest ?? local()], [["login"], o.login ?? login()]], at);

afterEach(() => vi.unstubAllGlobals());

describe("newer", () => {
  it("compares number by number", () => {
    expect(newer("1.0.210", "1.0.99")).toBe(true);
    expect(newer("1.0.99", "1.0.210")).toBe(false);
    expect(newer("1.0.210", "1.0.210")).toBe(false);
    expect(newer("2.0.0", "1.9.999")).toBe(true);
    expect(newer("1.1.0", "1.0.500")).toBe(true);
    for (const bad of [undefined, "", "1.0", "v1.0.2", "1.0.2-beta", " 1.0.2", "1.0.2.3", "1.0.x", "1.0.1234567890"]) {
      expect(newer(bad, "1.0.1")).toBe(false);
      expect(newer("1.0.1", bad)).toBe(false);
    }
  });
});

describe("Update Hop", () => {
  it("reads the status every 5 seconds until the client knows the newest Hop, then each minute", () => {
    expect(latestEvery(undefined)).toBe(5_000);
    expect(latestEvery("")).toBe(5_000);
    expect(latestEvery("1.0.210")).toBe(60_000);
  });

  it("says the version, then Updating, then why it could not start", () => {
    expect(updateLine("1.0.210", null)).toBe("Version 1.0.210 is out.");
    expect(updateLine("1.0.210", "")).toBe("Updating… Hop will open again by itself.");
    const why = "Move Hop to your Applications folder first, then update it.";
    expect(updateLine("1.0.210", why)).toBe(why);
  });

  it("asks the shell once, with update: true", async () => {
    const ask = vi.fn(async () => ({ started: true }));
    shell(ask);
    expect(await startUpdate()).toBe("");
    expect(ask).toHaveBeenCalledTimes(1);
    expect(ask).toHaveBeenCalledWith({ update: true });
    const why = "This account cannot change /Applications, so Hop cannot update itself there.";
    shell(async () => ({ started: false, message: why }));
    expect(await startUpdate()).toBe(why);
    shell(async () => ({ started: false }));
    expect(await startUpdate()).toBe("Hop could not start the update.");
    shell(() => Promise.reject(new Error("Hop cannot answer that.")));
    expect(await startUpdate()).toBe("Hop could not start the update.");
    vi.unstubAllGlobals();
    expect(await startUpdate()).toBe("Hop could not start the update.");
  });

  it("shows at the lower right of the Hop app's window, on a room", () => {
    shell();
    const { words, html } = box("/requests");
    expect(words).toBe("Version 1.0.210 is out. Update Hop");
    expect(html).toContain('class="update"');
    expect(html).toContain('aria-label="A newer Hop"');
  });

  it("asks the shell to update when Update Hop is pressed", () => {
    const ask = vi.fn(async () => ({ started: true }));
    shell(ask);
    box("/requests");
    on.get("Update Hop")!();
    expect(ask).toHaveBeenCalledWith({ update: true });
  });

  it("is on every page of the window, sign in and the first run's cards too", () => {
    shell();
    const setup: SetupStatus = { app: true, setup: true, server: "https://hop.ashpect.me", username: "", message: "", latest: "1.0.210" };
    const at = (mode: Mode, path: string) => box(path, { el: <AppRoutes />, mode }).words;
    expect(at({ kind: "setup", status: setup }, "/signin")).toContain("Update Hop");
    expect(at({ kind: "busy" }, "/")).toContain("Update Hop");
    expect(at(client(local({ welcome: true })), "/welcome")).toContain("Update Hop");
    expect(at(client(), "/requests")).toContain("Update Hop");
    expect(at(client(), "/menu")).not.toContain("Update Hop");
  });

  it("is never in the menu bar popover", () => {
    shell();
    expect(box("/menu").html).toBe("");
  });

  it("is never on the website", () => {
    expect(box("/").html).toBe("");
  });

  it("is never for a Hop outside an Applications folder", () => {
    shell();
    expect(box("/", { login: login({ can: false }) }).html).toBe("");
  });

  it("is never when this Hop is as new or newer, or before the client knows", () => {
    shell();
    expect(box("/", { login: login({ version: "1.0.210" }) }).html).toBe("");
    expect(box("/", { login: login({ version: "1.0.211" }) }).html).toBe("");
    expect(box("/", { latest: local({ latest: undefined }) }).html).toBe("");
  });

  it("keeps the toasts and the page's foot clear of the box", () => {
    expect(css).toContain("body:has(.update) .toasts { bottom: 132px; }");
    expect(css).toContain("body:has(.update) :is(.page, .auth main) { padding-bottom: 132px; }");
  });
});
