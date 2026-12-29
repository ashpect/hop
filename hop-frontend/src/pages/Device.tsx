// Device: the browser half of a device's sign in (decision 40, contract 4.1).
// `hop init` on a computer printed a code and opened this page with it; the
// owner, signed in here, says yes. The computer waits with a secret this page
// never sees, so a yes signs in that one waiting computer and nothing else.
// The page never acts on a code by itself: approving is a click.
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useMutation, useQuery } from "@tanstack/react-query";
import { api } from "../api";
import { ApiError, errorText } from "../api/http";
import { useMe } from "../lib/queries";
import { useTick } from "../lib/useTick";
import { toast } from "../components/Toast";
import { MainButton, StopButton } from "../ui/parts";

// "HOP-" and 6 characters with no I, L, O, 0 or 1: the server's rule.
const CODE_RE = /^HOP-[A-HJ-KM-NP-Z2-9]{6}$/;

// What a person might type or paste: lowercase, spaces, no prefix.
function normalize(raw: string): string {
  const body = raw.toUpperCase().replace(/^HOP[-\s]?/, "").replace(/[^A-Z0-9]/g, "").slice(0, 6);
  return body ? "HOP-" + body : "";
}

function countdown(expiresAt: string): string {
  const left = Math.max(0, new Date(expiresAt).getTime() - Date.now());
  return `${Math.floor(left / 60000)}:${String(Math.floor((left % 60000) / 1000)).padStart(2, "0")}`;
}

export function Device() {
  const me = useMe().data;
  const [params] = useSearchParams();
  const [code, setCode] = useState(() => normalize(params.get("code") ?? ""));
  const [done, setDone] = useState<"approved" | "denied" | null>(null);
  useTick(1000); // keeps "expires in" honest
  const valid = CODE_RE.test(code);

  const info = useQuery({
    queryKey: ["device-info", code],
    queryFn: () => api.deviceInfo(code),
    enabled: valid && !done,
    refetchInterval: false,
  });
  useEffect(() => setDone(null), [code]);

  const decide = useMutation({
    mutationFn: (yes: boolean) => (yes ? api.approveDevice(code) : api.denyDevice(code)),
    onSuccess: (res) => setDone(res.status),
    onError: (e) => toast(errorText(e), "err"),
  });
  const infoErr = info.error instanceof ApiError ? info.error : null;
  const busy = decide.isPending;

  return (
    <main className="page" style={{ maxWidth: 608 }}>
      <div className="auth-card" style={{ width: "100%" }}>
        <div className="label">Sign in a device</div>
        {done === "approved" ? (
          <>
            <div className="auth-title" style={{ marginTop: 14, fontSize: 28 }}>You can go back to that computer.</div>
            <div className="auth-line">It picks the sign in up within a few seconds and joins your devices. This code is used up.</div>
          </>
        ) : done === "denied" ? (
          <>
            <div className="auth-title" style={{ marginTop: 14, fontSize: 28 }}>Denied. Nothing was signed in.</div>
            <div className="auth-line">That code no longer works. If you did not start it, there is nothing more to do.</div>
          </>
        ) : (
          <>
            <div className="auth-title" style={{ marginTop: 14, fontSize: 28 }}>Is this your computer?</div>
            <div className="auth-line">
              Approving signs it in as <b>{me?.username}</b> and adds it to your devices. Approve only a code you just saw on your own screen.
            </div>
            <label className="field-label" htmlFor="dev-code">The code it showed</label>
            <input id="dev-code" className="input mono" value={code} onChange={(e) => setCode(normalize(e.target.value))} placeholder="HOP-XXXXXX"
              autoComplete="off" autoCapitalize="characters" autoCorrect="off" spellCheck={false} autoFocus={!params.get("code")} />
            {valid && info.data && (
              <div className="say-band">
                <div className="label">Asking to sign in</div>
                <div style={{ fontSize: 15, marginTop: 5 }}>
                  {info.data.hostname ? <code>{info.data.hostname}</code> : <span style={{ color: "var(--meta)" }}>a computer that did not give its name</span>}
                </div>
                <div className="note" style={{ marginTop: 6 }}>expires in {countdown(info.data.expires_at)}</div>
              </div>
            )}
            {valid && infoErr && (
              <div className="say-amber" role="status">
                {infoErr.status === 410
                  ? "That code has expired. Start the sign in again for a new one."
                  : infoErr.status === 404
                    ? "No sign in waits on that code. Check the characters, or start the sign in again."
                    : infoErr.message}
              </div>
            )}
            {valid && info.data?.elsewhere && (
              <div className="say-amber" role="status">
                This sign in was started on another network than the one you are on now. If you did not just start it yourself, click Deny.
              </div>
            )}
            <div style={{ display: "flex", gap: 10, marginTop: 22, flexWrap: "wrap" }}>
              <MainButton disabled={!valid || busy} onClick={() => decide.mutate(true)}>{busy ? "…" : "Approve this device"}</MainButton>
              <StopButton disabled={!valid || busy} onClick={() => decide.mutate(false)}>Deny</StopButton>
            </div>
          </>
        )}
      </div>
    </main>
  );
}
