// The real way: every call goes to the page's own origin. Behind the client's
// local door (hop run) that origin passes /api/v1 on to the server with the
// device's credential; behind the dev server, vite.config.ts proxies /api to
// the hop server; in the container, Caddy does. Errors are plain text, as the
// server writes them; JSON comes only with success (contract, conventions).
import { clearSession, getToken } from "../lib/auth";

const UNREACHABLE = "hop cannot reach the server right now.";

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

/** The client's door wants its key on every call (contract 4.9). The page that
    hop open's address answers keeps it in this origin's storage, which no page
    on another port can read. It is never a cookie: a browser sends a cookie of
    127.0.0.1 to every port of it. */
export function doorHeaders(): Record<string, string> {
  try {
    const key = localStorage.getItem("hop_door");
    return key ? { "X-Hop-Door": key } : {};
  } catch {
    return {};
  }
}

export async function call<T>(method: "GET" | "POST" | "PUT", path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json", ...doorHeaders() };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  // A session exists only when the app runs on its own. Through the door
  // there is none, and the door would drop it anyway (contract 4.9).
  const token = getToken();
  if (token) headers.Authorization = "Bearer " + token;

  let res: Response;
  try {
    res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  } catch {
    throw new ApiError(UNREACHABLE, 0);
  }
  if (!res.ok) {
    // An expired session: drop it, and the app shows sign in again.
    if (res.status === 401 && token) clearSession();
    // A proxy with no server behind it (the dev server, the door) answers 502 to 504 with nothing to say.
    const text = (await res.text()).trim();
    throw new ApiError(text || (res.status >= 502 ? UNREACHABLE : `HTTP ${res.status}`), res.status);
  }
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

/** The server's words for a failed call. Most errors are plain text; the
    Google sign-in exchange answers {"error": "..."}. */
export function errorText(e: unknown): string {
  const raw = (e instanceof Error ? e.message : String(e)).trim();
  if (raw.startsWith("{")) {
    try {
      const parsed = JSON.parse(raw) as { error?: unknown };
      if (typeof parsed.error === "string" && parsed.error.trim()) return parsed.error.trim();
    } catch {
      // not JSON after all
    }
  }
  return raw;
}
