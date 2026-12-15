import { api } from "../lib/api";
import type { ConnectionTarget, ConnectionsListResponse, PublicUser } from "../types";

export const getConnections = () => api.get<ConnectionsListResponse>("/connections");
export const requestConnection = (body: ConnectionTarget) =>
  api.post<PublicUser>("/connections/request", body);
export const acceptConnection = (body: ConnectionTarget) =>
  api.post<PublicUser>("/connections/accept", body);
// decline also cancels a request you sent
export const declineConnection = (body: ConnectionTarget) =>
  api.post<PublicUser>("/connections/decline", body);
// remove also revokes the grants and the rules between the two and rejects the asks waiting between them
export const removeConnection = (body: ConnectionTarget) =>
  api.post<PublicUser>("/connections/remove", body);
