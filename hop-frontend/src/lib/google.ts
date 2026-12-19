// google.ts: Google sign in, run by the hop server itself. "Continue with
// Google" sends the browser to START; the server comes back to
// /signin#google=<hand-over>, or to #google_error=again or =unverified, and
// the sign in page trades the hand-over for a session (pages/SignIn.tsx).
// Only a random hand-over travels in the address, after the "#", which no
// browser sends to a server.
import { api } from "../api";
import { ApiError, errorText } from "../api/http";
import type { GoogleSwapResponse, LoginResponse } from "../api/types";
import { peekNext } from "./next";

export const GOOGLE_START = "/api/v1/auth/google/start";

const AGAIN = "Google sign in did not finish. Try again.";
const UNVERIFIED = "Google says the email of this Google account is not verified, so hop cannot use it.";

// Read when this module loads, with the page: a return from Google comes with
// a "#", and must never go on to Google again by itself.
const loadedHash = globalThis.location?.hash ?? "";

export interface Fragment { handover?: string; say?: string }

/** what the address after "#" holds for Google sign in. Nothing of it is
    ever shown: a code gives one of hop's own sentences, anything else none. */
export function readFragment(hash: string): Fragment {
  const p = new URLSearchParams(hash.replace(/^#/, ""));
  const h = p.get("google") ?? "";
  if (/^[A-Za-z0-9_-]{1,128}$/.test(h)) return { handover: h };
  const code = p.get("google_error");
  return code === "again" ? { say: AGAIN } : code === "unverified" ? { say: UNVERIFIED } : {};
}

let taken = false;
/** the fragment of this page load, once: it leaves the address at once, with
    no new history entry, and the hand-over stays in memory only */
export function takeFragment(): Fragment {
  if (taken) return {};
  taken = true;
  const { hash, pathname, search } = window.location;
  if (!hash) return {};
  window.history.replaceState(window.history.state, "", pathname + search);
  return readFragment(hash);
}

let started = false;
/** Hop.app's browser way: its address ends in with=google, kept by the route
    guard while the person signs in. Signed out, with Google on, the card goes
    on to Google by itself, once per page load, and never on a page that came
    back with a "#". Back from Google does not land here again (replace). */
export function startByItself(on: boolean, loaded = loadedHash): boolean {
  if (started || !on || loaded) return false;
  const query = peekNext().split("?")[1] ?? "";
  if (new URLSearchParams(query).get("with") !== "google") return false;
  started = true;
  window.location.replace(GOOGLE_START);
  return true;
}

/** a server's address the Hop app's card may ask: http or https, a host, and
    nothing after it but a path. "" when it is not one. */
export function wholeServer(s: string): string {
  const t = s.trim().replace(/\/+$/, "");
  try {
    const u = new URL(t);
    return (u.protocol === "http:" || u.protocol === "https:") && u.host && !u.search && !u.hash && !u.username ? t : "";
  } catch {
    return "";
  }
}

export type GoogleStep = Extract<GoogleSwapResponse, { step: string }>;
/** One post of the swap, from any step: a session, a step to show, or the
    card again with the server's line in red (the hand-over is then
    forgotten). That is a 410 (the sign in has ended), or any refusal of the
    first post; any other refusal is thrown, and stays in its step. */
export async function swapHandover(handover: string, more: { username?: string; password?: string } = {}, first = false):
  Promise<{ session: LoginResponse } | { step: GoogleStep } | { card: string }> {
  try {
    const r = await api.googleSwap({ handover, ...more });
    return "token" in r ? { session: r } : { step: r };
  } catch (e) {
    if (!first && !(e instanceof ApiError && e.status === 410)) throw e;
    return { card: errorText(e) };
  }
}
