// How the app was opened (docs/internals.md 4.9, "GET /local/v1/status"):
//  - fixtures: VITE_FIXTURES=1, the sample world, signed in as Maya;
//  - client: through the client's local door, already signed in;
//  - locked: through the door, but not with `hop open`, so no key;
//  - standalone: on its own, with its own sign in;
//  - setup: the Hop app's door, this Mac not set up yet: sign in (step 1),
//    then its hop folder (step 2, status.step "folder");
//  - busy: the Hop app's door, while another hop runs on this Mac.
import { createContext, useContext } from "react";
import { doorHeaders } from "../api/http";
import type { LocalStatus, SetupStatus, ShellAsk } from "../api/types";

export type Mode =
  | { kind: "fixtures" }
  | { kind: "client"; status: LocalStatus }
  | { kind: "locked" }
  | { kind: "standalone" }
  | { kind: "setup"; status: SetupStatus }
  | { kind: "busy" };

export async function detectMode(fixtures: boolean, get: typeof fetch = fetch): Promise<Mode> {
  if (fixtures) return { kind: "fixtures" };
  try {
    const res = await get("/local/v1/status", { headers: { Accept: "application/json", ...doorHeaders() } });
    if (res.status === 401) return { kind: "locked" };
    if (!res.ok) return { kind: "standalone" };
    // Another host may answer 200 with its own page (a dev server's index.html):
    // only the door's JSON counts.
    const status = (await res.json()) as LocalStatus | SetupStatus | { app: true; busy: true };
    if (status && "app" in status && status.app && "busy" in status && status.busy) return { kind: "busy" };
    if (status && "setup" in status && status.setup && typeof status.server === "string") return { kind: "setup", status };
    return status && "device" in status && typeof status.username === "string" && status.device ? { kind: "client", status } : { kind: "standalone" };
  } catch {
    return { kind: "standalone" };
  }
}

export const ModeContext = createContext<Mode>({ kind: "standalone" });
export const useMode = (): Mode => useContext(ModeContext);

/** the client's local door is there: the agent can be connected and the hop folder opened */
export const hasDoor = (m: Mode): boolean => m.kind === "client" || m.kind === "fixtures";

/** the Hop app's window (or its menu bar popover): the shell listens on this
    bridge (window.webkit.messageHandlers.hop) */
type Bridge = { postMessage: (m: { open: string } | { height: number }) => void };
export function shell(): Bridge | null {
  const w = globalThis as { webkit?: { messageHandlers?: { hop?: Bridge } } };
  return w.webkit?.messageHandlers?.hop ?? null;
}

/** the shell's second handler, with a reply (hopAsk): open at login, the
    folder picker and Update Hop. null outside the Hop app's window. */
export function askShell<T>(m: ShellAsk): Promise<T> | null {
  const w = globalThis as { webkit?: { messageHandlers?: { hopAsk?: { postMessage: (m: ShellAsk) => Promise<T> } } } };
  return w.webkit?.messageHandlers?.hopAsk?.postMessage(m) ?? null;
}
export const hasShell = (): boolean => !!(globalThis as { webkit?: { messageHandlers?: { hopAsk?: unknown } } }).webkit?.messageHandlers?.hopAsk;

/** run inside the Hop app, not a browser: no terminal commands to tell the owner */
export const inApp = (m: Mode): boolean => m.kind === "setup" || m.kind === "busy" || (m.kind === "client" && !!m.status.app) || !!shell();

/** go to a page of the app: in the Hop app's popover the shell shows its
    window there; anywhere else this page goes there itself */
export function openPage(path: string, navigate: (path: string) => void): void {
  const bridge = shell();
  if (bridge) bridge.postMessage({ open: path });
  else navigate(path);
}

/** tell the shell the element's height, in CSS pixels, each time it changes */
export function postHeight(el: Element): () => void {
  const bridge = shell();
  if (!bridge || typeof ResizeObserver === "undefined") return () => {};
  let last = 0;
  const ro = new ResizeObserver(() => {
    const h = Math.ceil(el.getBoundingClientRect().height);
    if (h !== last) bridge.postMessage({ height: (last = h) });
  });
  ro.observe(el);
  return () => ro.disconnect();
}
