// Change server (docs/internals.md 4.9): what the app says about an address
// before it moves this device there. hop init says the same.
import type { SetupStatus } from "../api/types";

export const CAUTION = "This address is not encrypted. Use it only on a network you trust.";

/** said, and the change goes on, for a plain http address that is not on this
    computer or a home network: what goes to it can be read on the way */
export function caution(address: string): string {
  let host: string;
  try {
    const u = new URL(address.trim());
    if (u.protocol !== "http:") return "";
    host = u.hostname.toLowerCase();
  } catch {
    return "";
  }
  const home =
    host === "localhost" || host.endsWith(".local") || host === "[::1]" || /^\[f[cd]/.test(host) ||
    /^(127|10)\.\d+\.\d+\.\d+$/.test(host) || /^192\.168\.\d+\.\d+$/.test(host) || /^172\.(1[6-9]|2\d|3[01])\.\d+\.\d+$/.test(host);
  return home ? "" : CAUTION;
}

/** a path in the owner's home folder as ~/...: /Users/maya/Desktop/hop is ~/Desktop/hop */
export const homeWords = (path: string): string => path.replace(/^\/Users\/[^/]+(?=\/|$)/, "~");

/** the hop folder a sign in of the Hop app takes: the account this Mac was set
    up for keeps its own, and any other gets a new one, never that one's files */
export function setupFolder(s: SetupStatus, username: string, server: string, isNew: boolean): string {
  return !isNew && username.trim().toLowerCase() === s.username && server.trim() === s.server ? s.hop_folder : s.new_folder;
}
