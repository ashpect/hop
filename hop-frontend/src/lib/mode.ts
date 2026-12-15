// How the app was opened (impl/21-contract.md 4.9, "GET /local/v1/status"):
//  - fixtures: VITE_FIXTURES=1, the sample world, signed in as Maya;
//  - client: through the client's local door, already signed in;
//  - locked: through the door, but not with `hop open`, so no key;
//  - standalone: on its own, with its own sign in.
import { createContext, useContext } from "react";
import { doorHeaders } from "../api/http";
import type { LocalStatus } from "../api/types";

export type Mode =
  | { kind: "fixtures" }
  | { kind: "client"; status: LocalStatus }
  | { kind: "locked" }
  | { kind: "standalone" };

export async function detectMode(fixtures: boolean, get: typeof fetch = fetch): Promise<Mode> {
  if (fixtures) return { kind: "fixtures" };
  try {
    const res = await get("/local/v1/status", { headers: { Accept: "application/json", ...doorHeaders() } });
    if (res.status === 401) return { kind: "locked" };
    if (!res.ok) return { kind: "standalone" };
    // Another host may answer 200 with its own page (a dev server's index.html):
    // only the door's JSON counts.
    const status = (await res.json()) as LocalStatus;
    return status && typeof status.username === "string" && status.device ? { kind: "client", status } : { kind: "standalone" };
  } catch {
    return { kind: "standalone" };
  }
}

export const ModeContext = createContext<Mode>({ kind: "standalone" });
export const useMode = (): Mode => useContext(ModeContext);

/** the client's local door is there: the agent can be connected and the hop folder opened */
export const hasDoor = (m: Mode): boolean => m.kind === "client" || m.kind === "fixtures";
