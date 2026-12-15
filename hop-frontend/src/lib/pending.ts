import { ApiError } from "./api";

// A 🆕 v2 endpoint that isn't built yet answers with 404 (route absent → Go's
// default 404) or 0 (network/CORS). Treat both as "endpoint pending" so the v2
// shells degrade gracefully instead of looking broken.
export function isPending(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 404 || err.status === 0);
}
