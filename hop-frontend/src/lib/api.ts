// api.ts — the fetch wrapper. Three rules that matter:
//  1. Base URL is configuration (FE and API are different origins now).
//  2. Errors are PLAIN TEXT, not JSON (Go uses http.Error) → on !res.ok read
//     res.text() and throw Error(text). JSON-decode ONLY on success.
//  3. A 401 while authenticated = session expired (no refresh token in v1) →
//     clear the token and bounce to /login.
import { API_BASE, API_PREFIX } from "./config";
import { getToken, clearSession } from "./auth";

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  // some 🆕 endpoints don't exist yet; callers that expect graceful 404s read
  // err.status rather than treating it as fatal.
}

async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const { method = "GET", body } = opts;
  const headers: Record<string, string> = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const token = getToken();
  if (token) headers["Authorization"] = "Bearer " + token;

  let res: Response;
  try {
    res = await fetch(API_BASE + API_PREFIX + path, {
      method,
      headers: Object.keys(headers).length ? headers : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(
      `broker unreachable at ${API_BASE} — is the server running and reachable?`,
      0,
    );
  }

  if (!res.ok) {
    // 401 while we hold a token → the session expired; tear it down so the
    // protected-route wrapper redirects to /login.
    if (res.status === 401 && token) {
      clearSession();
    }
    const text = (await res.text()).trim();
    throw new ApiError(text || `HTTP ${res.status}`, res.status);
  }

  // Success: some endpoints (revoke, etc.) may return an empty body.
  const text = await res.text();
  if (!text) return undefined as T;
  return JSON.parse(text) as T;
}

// Most handlers answer errors as PLAIN TEXT (http.Error), but the newer JSON
// handlers (the Clerk exchange) answer {"error": "…"}. Unwrap either into one
// sentence fit for a card.
export function apiErrorMessage(e: unknown): string {
  const raw = (e instanceof Error ? e.message : String(e)).trim();
  if (raw.startsWith("{")) {
    try {
      const parsed = JSON.parse(raw) as { error?: unknown };
      if (typeof parsed.error === "string" && parsed.error.trim()) {
        return parsed.error.trim();
      }
    } catch {
      // not JSON after all — fall through to the raw text
    }
  }
  return raw;
}

export const api = {
  get: <T>(path: string) => request<T>(path),
  post: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "POST", body }),
  put: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: "PUT", body }),
};
