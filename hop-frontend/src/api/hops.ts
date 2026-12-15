import { api } from "../lib/api";
import type { HopsListResponse } from "../types";

export const getHops = () => api.get<HopsListResponse>("/hops");
