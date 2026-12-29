// The rooms' data. Each read is one query that polls (lib/queryClient.ts);
// each change reads everything again when it is done, so every count on the
// page (the badge, a section label, a heading line) agrees after an answer.
import { useState } from "react";
import { skipToken, useMutation, useQuery, useQueryClient, type QueryKey } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { api } from "../api";
import type { ActivityQuery, GrantsQuery } from "../api";
import { errorText } from "../api/http";
import type { FolderPick, IntegrationsResponse, LoginItem, WebAgent, WebAgentsResponse } from "../api/types";
import { toast } from "../components/Toast";
import { signOut } from "./auth";
import { askShell, hasDoor, hasShell, useMode } from "./mode";
import { proposalApproved } from "./words";

export const useMe = () => useQuery({ queryKey: ["me"], queryFn: api.me, refetchInterval: false, staleTime: Infinity });
export const useWaiting = (enabled = true) => useQuery({ queryKey: ["requests"], queryFn: api.waiting, enabled });
export const useGrants = (q: GrantsQuery = {}, enabled = true) => useQuery({ queryKey: ["grants", q], queryFn: () => api.grants(q), enabled });
export const useResources = () => useQuery({ queryKey: ["resources"], queryFn: api.resources });
export const useDevices = (enabled = true) => useQuery({ queryKey: ["devices"], queryFn: api.devices, enabled });
/** oldest first, as they came. An older server has no such list: then there is no data, only an error */
export const useWebAgents = (every = 5000) =>
  useQuery({ queryKey: ["web-agents"], queryFn: api.webAgents, refetchInterval: every, select: oldestFirst });
const oldestFirst = (d: WebAgentsResponse): WebAgent[] => d.agents.slice().reverse();
export const useActivity = (q: ActivityQuery, enabled = true) => useQuery({ queryKey: ["activity", q], queryFn: () => api.activity(q), enabled });
export const useConnections = () => useQuery({ queryKey: ["connections"], queryFn: api.connections });
export const useRules = () => useQuery({ queryKey: ["rules"], queryFn: api.rules });
/** the open rule conversation: read after every change and on focus, not polled */
export const useConversation = () => useQuery({ queryKey: ["conversation"], queryFn: api.conversation, refetchInterval: false });
/** the client's local door; only asked when there is one */
export const useLocal = (enabled: boolean) =>
  useQuery({ queryKey: ["local"], queryFn: api.localStatus, enabled, refetchInterval: false });
/** the server's own address, for what is copied or opened elsewhere: the client's
    server, as it is now (Change server moves it); on its own, the server the dev
    server passes /api to, or this page's origin */
export function useServer(): string {
  const mode = useMode();
  const local = useLocal(hasDoor(mode)).data;
  return local?.server ?? (mode.kind === "client" ? mode.status.server : import.meta.env.VITE_API_BASE || window.location.origin);
}
/** the apps this Mac's Claude Code uses. Each look starts a program there, so
    it is asked on opening and focus, and every 2 seconds only while one is being
    added or looked at: never on an interval while quiet */
export const useApps = (enabled: boolean) =>
  useQuery({ queryKey: ["apps"], queryFn: api.integrations, enabled, refetchInterval: (q) => appsEvery(q.state.data) });
export const appsEvery = (d?: IntegrationsResponse): number | false =>
  d?.integrations.some((i) => i.state === "adding" || i.state === "looking") ? 2000 : false;
/** what the app itself keeps from page to page. In the same cache as the
    server's answers, so that it goes with them when the session ends (lib/auth.ts) */
export const useKept = <T,>(queryKey: QueryKey, none: T): T => useQuery<T>({ queryKey, queryFn: skipToken, gcTime: Infinity }).data ?? none;
/** Open Hop when you log in, through the Hop app's shell; only asked inside it */
export const useLoginItem = () =>
  useQuery({ queryKey: ["login"], queryFn: () => askShell<LoginItem>({ ask: "login" })!, enabled: hasShell(), refetchInterval: false });
/** a change of server, through the door; read every 2 seconds while it waits */
export const useServerChange = (enabled: boolean) =>
  useQuery({ queryKey: ["server-change"], queryFn: api.serverChange, enabled,
    refetchInterval: (q) => (q.state.data?.state === "waiting" ? 2000 : false) });

/** Copy or Link under Add resource, in the Hop app: the Mac's folder panel,
    then the door. The toast's words, or "" when the panel was closed with no
    folder; a refusal throws the door's own sentence. */
export async function addFolder(how: "copy" | "link", hopFolder: string): Promise<string> {
  const r = await askShell<FolderPick>({ ask: "folder" });
  if (!r?.path) return "";
  if (how === "link") return `Linked ${(await api.linkFolder(r.path)).name}.`;
  return `Copied ${(await api.copyFolder(r.path)).name} into ${hopFolder}.`;
}

/** a change. A failure shows the server's own words. */
export function useChange<V, T>(fn: (v: V) => Promise<T>, onDone?: (t: T, v: V) => void) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: onDone,
    onError: (e) => toast(errorText(e), "err"),
    onSettled: () => qc.invalidateQueries(),
  });
}

/** Sign out (design: IconMenu, Settings). The Hop app asks first (ask), then
    signs this Mac out through its door and loads the app again, at step 1. On
    its own the app signs out at once. With hop run there is none: null. */
export function useSignOut(): { ask: boolean; busy: boolean; go: () => void } | null {
  const mode = useMode();
  const navigate = useNavigate();
  const localApp = useLocal(hasDoor(mode)).data?.app; // the sample world's door says it is the Hop app here
  const app = (mode.kind === "client" && !!mode.status.app) || !!localApp;
  const mac = useChange((_: void) => api.signOutMac(), () => window.location.assign("/"));
  if (mode.kind === "standalone") return { ask: false, busy: false, go: () => { signOut(); navigate("/signin"); } };
  return app ? { ask: true, busy: mac.isPending, go: () => mac.mutate() } : null;
}

/** Revoke on a grant: the grant ends now. Its line stays, dimmed, reading
    "Revoked", until the owner leaves the page (hop-design.md 5.6; Version 1
    has no Undo). withGone puts the revoked lines back into a fresh list;
    markGone does the same for lines another change ended (Revoke everything). */
export function useRevokeGrant<T extends { id: number }>() {
  const [gone, setGone] = useState<T[]>([]);
  const change = useChange((g: T) => api.revokeGrant(g.id), (_r, g) => setGone((x) => [...x, g]));
  return {
    revoke: (g: T) => change.mutate(g),
    markGone: (list: T[]) => setGone((x) => [...x, ...list.filter((g) => !x.some((y) => y.id === g.id))]),
    isGone: (id: number) => gone.some((g) => g.id === id),
    withGone: (list: T[]) => [...list.filter((x) => !gone.some((g) => g.id === x.id)), ...gone],
  };
}

/** Home's tab that opens by itself: the people's when they have requests or
    nobody has, else the agents'. It stays the one it was while that still has
    cards, so a request that arrives never puts another card under the pointer */
export const openTab = (was: "people" | "agents" | null, people: number, agents: number): "people" | "agents" =>
  was && (was === "people" ? people : agents) ? was : people || !agents ? "people" : "agents";

/** grants soonest to end first, no end last (decision 36) */
export function soonestFirst(a: { ends_at: string | null }, b: { ends_at: string | null }): number {
  const x = a.ends_at ?? "9999", y = b.ends_at ?? "9999";
  return x < y ? -1 : x > y ? 1 : 0;
}

/** one agent's request, any state (custom resources contract 5.5) */
export const useProposal = (id: string) => useQuery({ queryKey: ["proposal", id], queryFn: () => api.proposal(id) });

/** Approve on an agent's card on Home, on any device of the owner or the web:
    with the actions its card in Add resources has picked at first. Like
    useDecide it reads everything again */
export const useApprove = () =>
  useChange(
    (v: { id: string; on: string[] }) => api.decideProposal(v.id, "approve", v.on),
    ({ proposal: p }, v) => toast(proposalApproved(p, v.on.length, p.actions.length), "ok"),
  );

/** Allow or Deny on any device of the owner (contract 3.5) */
export function useDecide() {
  return useChange(
    (v: { id: string; answer: "allow" | "deny" }) => api.decide(v.id, v.answer),
    ({ request: r }) => {
      // Ex16: the grant is made, but the device that holds the resource cannot run it now.
      if (r.state === "failed" && r.reason === "unreachable")
        toast(`Allowed, but nothing ran: ${r.device?.name ?? "the device"} cannot be reached right now.`, "warn");
    },
  );
}
