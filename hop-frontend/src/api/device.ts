import { api } from "../lib/api";
import type { DeviceDecideResponse, DeviceInfoResponse } from "../types";

// The browser half of the CLI login flow (backend: internal/app/device). The
// terminal already holds the other half — a secret this app never sees — so
// all the page can do is say yes or no to a code a human read off their screen.

// info is PUBLIC and identity-free: what machine is asking, and until when.
export const getDeviceInfo = (code: string) =>
  api.get<DeviceInfoResponse>(`/device/info?code=${encodeURIComponent(code)}`);

// approve binds THIS signed-in account to the waiting terminal — the only
// place an identity is attached to a device login.
export const approveDevice = (user_code: string) =>
  api.post<DeviceDecideResponse>("/device/approve", { user_code });

export const denyDevice = (user_code: string) =>
  api.post<DeviceDecideResponse>("/device/deny", { user_code });
