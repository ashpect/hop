import { api } from "../lib/api";
import type { PairStartResponse, PairStatusResponse } from "../types";

// start mints a short-lived pairing code for the logged-in user. The agent
// claims it (POST /pair/claim, public) for a fresh key — the raw key never
// rides the paste-prompt.
export const startPairing = () => api.post<PairStartResponse>("/pair/start", {});

// status polls a code the dashboard started (→ "connected ✓" UX).
export const getPairingStatus = (id: string) =>
  api.get<PairStatusResponse>(`/pair/status?id=${encodeURIComponent(id)}`);
