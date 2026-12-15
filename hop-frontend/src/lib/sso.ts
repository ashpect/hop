// sso.ts — the Google sign-in gate, and the one place that knows whether it
// exists at all. EVERYTHING Clerk hangs off VITE_CLERK_PUBLISHABLE_KEY: unset
// (the default) means no <ClerkProvider>, no button, no vendor chunk fetched —
// the password form is the whole login page, exactly as before.
//
// This module deliberately imports NOTHING from @clerk/clerk-react. The pages
// that read its state (SignIn, ClaimUsername, SsoFinish) stay Clerk-free, so
// the SDK only ever loads inside the lazily-imported components under src/auth/.
import { useSyncExternalStore } from "react";
import { clearSession } from "./auth";
import { clearNext, setSignedOut } from "./next";

export const CLERK_PUBLISHABLE_KEY: string = (
  import.meta.env.VITE_CLERK_PUBLISHABLE_KEY ?? ""
).trim();

// The single gate. Every Clerk route, button and provider is behind it.
export const clerkEnabled: boolean = CLERK_PUBLISHABLE_KEY.length > 0;

// Where the OAuth round-trip lives. `/sso-callback` is handed to Clerk as the
// return URL; `/sso-finish` is where it parks us while we swap the Clerk token
// for a hop JWT.
export const SSO_CALLBACK_PATH = "/sso-callback";
export const SSO_FINISH_PATH = "/sso-finish";
export const CLAIM_USERNAME_PATH = "/claim-username";

// Pages the bridge may navigate AWAY from once it has an answer. Anywhere else
// (the landing page, a deep link) we resume the session silently instead of
// yanking the reader somewhere they didn't ask to go.
export const AUTH_PATHS: string[] = [
  "/signin",
  SSO_CALLBACK_PATH,
  SSO_FINISH_PATH,
  CLAIM_USERNAME_PATH,
];

export type ExchangeStatus = "idle" | "exchanging" | "error";

export interface ClerkState {
  status: ExchangeStatus;
  message: string; // human error text, already unwrapped from {"error": …}
  notConfigured: boolean; // 501 — this broker has no Clerk keys
  hasSignupToken: boolean; // first-time Google user, mid /claim-username
}

const IDLE: ClerkState = {
  status: "idle",
  message: "",
  notConfigured: false,
  hasSignupToken: false,
};

let state: ClerkState = IDLE;

// The signup token is a short-lived capability to CREATE an account: memory
// only, never localStorage — closing the tab throws it away (a fresh one is
// minted on the next exchange).
let signupToken = "";
let usernameHint = "";
// Google's display name, carried through so the new account is "Maya Rao" and
// not "maya-rao" (the complete endpoint takes an optional name).
let displayName = "";

const listeners = new Set<() => void>();

function set(next: Partial<ClerkState>): void {
  state = { ...state, ...next };
  for (const l of listeners) l();
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

const snapshot = () => state;

/** Reactive view of the Clerk exchange (status, error notice, signup token). */
export function useClerkState(): ClerkState {
  return useSyncExternalStore(subscribe, snapshot, snapshot);
}

export function setExchanging(): void {
  set({ status: "exchanging", message: "", notConfigured: false });
}

export function setExchangeIdle(): void {
  set({ status: "idle", message: "", notConfigured: false });
}

export function setExchangeError(message: string, notConfigured: boolean): void {
  set({ status: "error", message, notConfigured });
}

export function setSignupToken(token: string, hint: string, name: string): void {
  signupToken = token;
  usernameHint = hint;
  displayName = name;
  set({ status: "idle", message: "", notConfigured: false, hasSignupToken: !!token });
}

export function getSignupToken(): string {
  return signupToken;
}

export function getUsernameHint(): string {
  return usernameHint;
}

export function getDisplayName(): string {
  return displayName;
}

export function clearSignupToken(): void {
  signupToken = "";
  usernameHint = "";
  displayName = "";
  set({ hasSignupToken: false });
}

/* ---- sign-out, both halves ------------------------------------------------
   Shell can't call Clerk's signOut directly without importing the SDK, so the
   bridge registers it here while a provider is mounted. With no key the
   registry stays empty and signOutEverywhere() is exactly clearSession(). */

type SignOutFn = () => Promise<unknown>;
let clerkSignOut: SignOutFn | null = null;
let signingOut = false;

export function registerClerkSignOut(fn: SignOutFn | null): void {
  clerkSignOut = fn;
}

/** True while a sign-out is in flight — the bridge must not re-log us in. */
export function isSigningOut(): boolean {
  return signingOut;
}

export async function signOutEverywhere(): Promise<void> {
  signingOut = true;
  // hop's own session goes first and synchronously: a slow (or navigating)
  // Clerk signOut must never leave the JWT behind in localStorage.
  clearSession();
  clearSignupToken();
  // Deliberately signing out is not an interrupted errand — the next sign-in
  // should land home, not back on the page they just left (lib/next.ts).
  clearNext();
  setSignedOut(true);
  setExchangeIdle();
  try {
    await clerkSignOut?.();
  } catch {
    // best effort — the local session is already gone, which is what matters
  }
  signingOut = false;
}

/* ---- username suggestion --------------------------------------------------
   A courtesy prefill for /claim-username, derived from the Google identity.
   Must satisfy ^[a-z][a-z0-9_-]{2,31}$ or we offer nothing. */
export function suggestUsername(...candidates: (string | undefined | null)[]): string {
  for (const raw of candidates) {
    if (!raw) continue;
    const local = raw.split("@")[0] ?? "";
    const slug = local
      .toLowerCase()
      .replace(/[^a-z0-9_-]+/g, "-")
      .replace(/^[^a-z]+/, "")
      .replace(/-+$/, "")
      .slice(0, 32);
    if (/^[a-z][a-z0-9_-]{2,31}$/.test(slug)) return slug;
  }
  return "";
}
