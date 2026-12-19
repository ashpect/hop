// auth.ts: token + current-user store backed by localStorage, with a tiny
// subscription so React components re-render on login/logout (via useSyncStore).
import { useSyncExternalStore } from "react";
import type { LoginResponse } from "../api/types";
import { clearNext, setSignedOut } from "./next";
import { queryClient } from "./queryClient";

export interface Session {
  id: string;
  username: string;
  name: string;
  email: string;
  token: string; // JWT
}

const LS_SESSION = "hop-spa-session";

function load(): Session | null {
  try {
    const raw = localStorage.getItem(LS_SESSION);
    if (!raw) return null;
    const s = JSON.parse(raw) as Session;
    // Require a token to resume: a tokenless session would just 401.
    return s && s.username && s.token ? s : null;
  } catch {
    return null;
  }
}

let session: Session | null = load();
const listeners = new Set<() => void>();

function emit() {
  for (const l of listeners) l();
}

export function getSession(): Session | null {
  return session;
}

export function getToken(): string | null {
  return session?.token ?? null;
}

export function setSession(s: LoginResponse): void {
  // signing in as someone else without signing out first: drop their data too
  if (session?.id !== s.id) queryClient.clear();
  session = {
    id: s.id,
    username: s.username,
    name: s.name,
    email: s.email,
    token: s.token,
  };
  localStorage.setItem(LS_SESSION, JSON.stringify(session));
  emit();
}

export function clearSession(): void {
  session = null;
  localStorage.removeItem(LS_SESSION);
  // Sign out and an expired token (lib/api.ts) both end here: the next person
  // in this tab must not see this one's requests, grants or rules.
  queryClient.clear();
  emit();
}

/** Sign out, when the app runs on its own. Signing out on purpose is not an
    interrupted errand: the next sign in lands home (lib/next.ts). */
export function signOut(): void {
  clearSession();
  clearNext();
  setSignedOut(true);
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

// React hook: current session (or null), reactive to login/logout.
export function useSession(): Session | null {
  return useSyncExternalStore(subscribe, getSession, getSession);
}
