import { api } from "../lib/api";
import type {
  CreateKeyRequest,
  CreateKeyResponse,
  KeysListResponse,
  RevokeKeyRequest,
} from "../types";

export const getKeys = () => api.get<KeysListResponse>("/keys");
export const createKey = (body: CreateKeyRequest) =>
  api.post<CreateKeyResponse>("/keys", body);
export const revokeKey = (body: RevokeKeyRequest) =>
  api.post<{ status: string }>("/keys/revoke", body);
