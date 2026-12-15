// next.ts — "finish signing in, then take me back where I was going".
//
// The device-approval page (/device) is protected, but the person following a
// code from their terminal usually isn't signed in yet. The route guard parks
// the intended path here before bouncing to /signin, and every sign-in landing
// reads it back. sessionStorage rather than router state on purpose: the
// Google path leaves the SPA entirely and comes back through a redirect, which
// no in-memory state survives.
const KEY = "hop-spa-next";

// Only a same-origin path is ever stored — a leading "//" or a scheme would
// make this an open redirect, and the value is attacker-reachable via the URL.
const SAFE_PATH = /^\/(?!\/)[\w\-/]*(\?[^#]*)?$/;

// Set by Sign out until someone is signed in again, in this page load only.
// Neither the render at the old page during Sign out nor Back into the last
// person's pages may park a page for the next person. A fresh load (a /device
// link) starts clear.
let signedOut = false;
export function setSignedOut(v: boolean): void {
  signedOut = v;
}

export function rememberNext(path: string): void {
  if (signedOut || !path || path === "/" || path.startsWith("/signin") || !SAFE_PATH.test(path)) return;
  try {
    sessionStorage.setItem(KEY, path);
  } catch {
    // Private mode / storage disabled: the return trip is a nicety, not the flow.
  }
}

// peekNext reads without consuming, so it is safe to call during render (React
// may run a render twice). clearNext is what actually spends it, once we've
// landed.
export function peekNext(fallback = "/home"): string {
  try {
    return sessionStorage.getItem(KEY) || fallback;
  } catch {
    return fallback;
  }
}

export function clearNext(): void {
  try {
    sessionStorage.removeItem(KEY);
  } catch {
    // ignore
  }
}
