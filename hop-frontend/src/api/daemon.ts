import { api } from "../lib/api";
import type {
  DaemonStatus,
  RegisterDaemonRequest,
  RegisterDaemonResponse,
} from "../types";

export const getDaemon = () => api.get<DaemonStatus>("/daemon");
export const registerDaemon = (body: RegisterDaemonRequest) =>
  api.post<RegisterDaemonResponse>("/daemon", body);
