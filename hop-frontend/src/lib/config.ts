// API base is configuration, not host-following: the SPA and the Go broker are
// different origins now (CORS is `*`). For a LAN demo, set VITE_API_BASE to the
// broker's LAN IP (e.g. http://192.168.1.42:3000) at build/run time.
// Set but empty (the container build) means this page's own origin, so the
// pairing note and the key note still name a host an agent can reach.
export const API_BASE: string =
  (import.meta.env.VITE_API_BASE ?? "http://localhost:3000") || window.location.origin;

// All wired routes live under /api/v1. The MCP endpoint (/mcp) is not used here.
export const API_PREFIX = "/api/v1";

// Live-list refetch cadence — matches dashboard.html's 4s poll loop.
export const POLL_MS = 4000;
