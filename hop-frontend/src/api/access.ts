import { api } from "../lib/api";
import type {
  AccessCheckResponse,
  CreateResourceTypeRequest,
  CatalogEntry,
  DecideRequest,
  DecideResponse,
  GrantsListResponse,
  RequestsListResponse,
  ResourcesResponse,
  RevokeGrantRequest,
} from "../types";

/* ---- resources catalog (✅) ---- */
export const getResources = () => api.get<ResourcesResponse>("/resources");

/* ---- incoming requests (✅) ---- */
export const getRequests = () => api.get<RequestsListResponse>("/requests");
export const decideRequest = (body: DecideRequest) =>
  api.post<DecideResponse>("/requests/decide", body);

/* ---- grants (✅) ---- */
export const getGrants = () => api.get<GrantsListResponse>("/grants");
export const revokeGrant = (body: RevokeGrantRequest) =>
  api.post<{ status: string }>("/grants/revoke", body);

/* ---- access check (✅) ---- */
export const checkAccess = (params: {
  receiver: string;
  resource_type: string;
  permission: string;
}) => {
  const q = new URLSearchParams(params).toString();
  return api.get<AccessCheckResponse>(`/access/check?${q}`);
};

/* ---- 🆕 v2 (FE-defined, backend later) ---- */
export const createResourceType = (body: CreateResourceTypeRequest) =>
  api.post<CatalogEntry>("/resources/types", body);
