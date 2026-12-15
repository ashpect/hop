// User lookup — backs Discover and the Person page. POST /getUserByUsername
// (JWT-gated) answers the username, the name and the caller's connection
// state with them; 404 = no such user, which Discover treats as a state.
import { api } from "../lib/api";
import type { PublicUser } from "../types";

export const findUser = (username: string) =>
  api.post<PublicUser>("/getUserByUsername", { username });
