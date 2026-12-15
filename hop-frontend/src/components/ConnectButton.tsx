// ConnectButton — the connection control on Discover, People and Person:
// Ask to connect, Request sent + Cancel, Accept + Decline, or Connected.
// Remove connection is not here: it lives on the Person page, behind a confirm.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  acceptConnection,
  declineConnection,
  requestConnection,
} from "../api/connections";
import { Pill } from "./ui";
import { toast } from "./Toast";
import type { ConnectionState, PublicUser } from "../types";

type Act = "request" | "accept" | "decline";
const CALLS = { request: requestConnection, accept: acceptConnection, decline: declineConnection };

export function ConnectButton({ username, state }: { username: string; state: ConnectionState }) {
  const qc = useQueryClient();
  const act = useMutation({
    mutationFn: (a: Act) => CALLS[a]({ username }),
    onSuccess: (u: PublicUser, a) => {
      qc.invalidateQueries({ queryKey: ["connections"] });
      // every ["user", …] key: Discover keys by what was typed, which may differ in case from the stored username
      qc.invalidateQueries({ queryKey: ["user"] });
      if (u.state === "connected") toast(`You and @${username} are connected.`, "ok");
      else if (a === "request") toast(`Asked @${username} to connect.`, "ok");
      else toast(state === "sent" ? "Request cancelled." : "Declined.");
    },
    onError: (e: Error) => toast(e.message || "Something went wrong.", "err"),
  });
  const busy = act.isPending;
  const note = (text: string, color: string) => (
    <span style={{ fontSize: 13, fontWeight: 600, color, whiteSpace: "nowrap" }}>{text}</span>
  );

  return (
    <span style={{ display: "flex", alignItems: "center", gap: 8, flex: "none" }}>
      {state === "none" && (
        <Pill variant="dark" size="sm" disabled={busy} onClick={() => act.mutate("request")}>
          Ask to connect
        </Pill>
      )}
      {state === "sent" && (
        <>
          {note("Request sent", "var(--ink-muted)")}
          <Pill size="sm" disabled={busy} onClick={() => act.mutate("decline")}>
            Cancel
          </Pill>
        </>
      )}
      {state === "received" && (
        <>
          <Pill variant="dark" size="sm" disabled={busy} onClick={() => act.mutate("accept")}>
            Accept
          </Pill>
          <Pill size="sm" disabled={busy} onClick={() => act.mutate("decline")}>
            Decline
          </Pill>
        </>
      )}
      {state === "connected" && note("Connected", "var(--green-deep)")}
    </span>
  );
}
