// 🆕 v2 — FE-defined; the backend GET/PUT /me endpoints are not built yet, so
// callers handle a 404/0 (endpoint pending) gracefully.
import { api } from "../lib/api";
import type { Me, UpdateMeRequest } from "../types";

export const getMe = () => api.get<Me>("/me");
export const updateMe = (body: UpdateMeRequest) => api.put<Me>("/me", body);
