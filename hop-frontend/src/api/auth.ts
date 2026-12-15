import { api } from "../lib/api";
import type {
  ClerkAuthResponse,
  ClerkCompleteRequest,
  ClerkExchangeRequest,
  LoginRequest,
  LoginResponse,
  RegisterRequest,
  RegisterResponse,
} from "../types";

export const login = (body: LoginRequest) =>
  api.post<LoginResponse>("/login", body);

export const register = (body: RegisterRequest) =>
  api.post<RegisterResponse>("/register", body);

// Google sign-in, step 1: the Clerk session token in, a hop session (or a
// "pick a username first" ticket) out. 501 = this broker has no Clerk config.
export const clerkExchange = (body: ClerkExchangeRequest) =>
  api.post<ClerkAuthResponse>("/auth/clerk", body);

// Google sign-in, step 2 (first-timers only): claim the hop name.
export const clerkComplete = (body: ClerkCompleteRequest) =>
  api.post<LoginResponse>("/auth/clerk/complete", body);
