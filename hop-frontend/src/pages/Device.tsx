// Device — the browser half of the CLI login flow (backend:
// internal/app/device). A terminal running `hop init` printed a short code and
// is now waiting; this page is where the human says "yes, that's me".
//
// What makes it safe is what this page CANNOT do: the terminal holds a secret
// the browser never sees, so approving a code hands the session to that one
// waiting process and to nothing else. And it's a protected route on purpose —
// the approval IS the signed-in identity being lent out, so there has to be a
// signed-in identity to lend. Arriving signed-out goes through the normal
// sign-in and lands right back here, code and all (lib/next.ts).
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useMutation, useQuery } from "@tanstack/react-query";
import { approveDevice, denyDevice, getDeviceInfo } from "../api/device";
import { ApiError } from "../lib/api";
import { useSession } from "../lib/auth";
import { useTick } from "../lib/useTick";
import { Pill } from "../components/ui";
import { toast } from "../components/Toast";

// "HOP-" + 6 chars from the unambiguous alphabet (no I/L/O/0/1) — the server's
// rule, mirrored so the button can't be pressed on a half-typed code.
const CODE_RE = /^HOP-[A-HJ-KM-NP-Z2-9]{6}$/;

// Accept what a human might type or paste: lowercase, spaces, no prefix.
function normalize(raw: string): string {
  const body = raw
    .toUpperCase()
    .replace(/^HOP[-\s]?/, "")
    .replace(/[^A-Z0-9]/g, "")
    .slice(0, 6);
  return body ? "HOP-" + body : "";
}

function countdown(expiresAt: string): string {
  const left = Math.max(0, new Date(expiresAt).getTime() - Date.now());
  const m = Math.floor(left / 60000);
  const s = Math.floor((left % 60000) / 1000);
  return `${m}:${String(s).padStart(2, "0")}`;
}

export function Device() {
  const session = useSession();
  const [params] = useSearchParams();
  const [code, setCode] = useState(() => normalize(params.get("code") ?? ""));
  const [done, setDone] = useState<"approved" | "denied" | null>(null);
  useTick(1000); // keeps the "expires in" honest

  const valid = CODE_RE.test(code);

  // The prefilled code's display card: which machine is asking. 404/410 here
  // are ordinary answers (bad or expired code), never a crash.
  const infoQ = useQuery({
    queryKey: ["device-info", code],
    queryFn: () => getDeviceInfo(code),
    enabled: valid && !done,
    retry: false,
    refetchOnWindowFocus: false,
  });

  // A code that arrived in the URL is worth reading out to the user, but the
  // page must never act on it by itself — approval is a deliberate click.
  useEffect(() => {
    setDone(null);
  }, [code]);

  const decide = useMutation({
    mutationFn: ({ approve }: { approve: boolean }) =>
      approve ? approveDevice(code) : denyDevice(code),
    onSuccess: (res) => {
      setDone(res.status);
      toast(
        res.status === "approved"
          ? "Approved — your terminal is signing in."
          : "Denied. Nothing was signed in.",
        res.status === "approved" ? "ok" : "warn",
      );
    },
    onError: (e: Error) => toast(e.message || "That didn't work.", "err"),
  });

  const infoErr = infoQ.error instanceof ApiError ? infoQ.error : null;
  const busy = decide.isPending;

  return (
    <div style={{ maxWidth: 560, margin: "0 auto" }}>
      <div className="card" style={{ padding: 32 }}>
        <div className="eyebrow body">Sign in a terminal</div>

        {done === "approved" ? (
          <>
            <div className="serif" style={{ fontSize: 28, marginTop: 14, color: "var(--ink)" }}>
              You can return to your terminal.
            </div>
            <div style={{ fontSize: 14, lineHeight: 1.6, color: "var(--ink-mid)", marginTop: 10 }}>
              It picks the sign-in up within a few seconds and carries on where it left
              off. This code is spent — it can't be used again, here or anywhere.
            </div>
          </>
        ) : done === "denied" ? (
          <>
            <div className="serif" style={{ fontSize: 28, marginTop: 14, color: "var(--ink)" }}>
              Denied. Nothing was signed in.
            </div>
            <div style={{ fontSize: 14, lineHeight: 1.6, color: "var(--ink-mid)", marginTop: 10 }}>
              That code is dead now. If it wasn't you who started it, nothing further is
              needed — no session was ever created.
            </div>
          </>
        ) : (
          <>
            <div className="serif" style={{ fontSize: 28, marginTop: 14, color: "var(--ink)" }}>
              Is this your terminal?
            </div>
            <div style={{ fontSize: 14, lineHeight: 1.6, color: "var(--ink-mid)", marginTop: 10 }}>
              Approving signs it in as{" "}
              <b>@{session?.username}</b> — the same session this browser holds. Only
              approve a code you just saw printed on your own screen.
            </div>

            <label className="field-label" htmlFor="dev-code">
              The code your terminal printed
            </label>
            <input
              id="dev-code"
              className="input mono"
              style={{ letterSpacing: "0.12em", fontSize: 17 }}
              value={code}
              onChange={(e) => setCode(normalize(e.target.value))}
              placeholder="HOP-XXXXXX"
              autoComplete="off"
              autoCapitalize="characters"
              autoCorrect="off"
              spellCheck={false}
              autoFocus={!params.get("code")}
              onKeyDown={(e) => {
                if (e.key === "Enter" && valid && !busy) decide.mutate({ approve: true });
              }}
            />

            {valid && infoQ.data && (
              <div className="card-band" style={{ padding: "14px 18px", marginTop: 14 }}>
                <div className="eyebrow">Asking to sign in</div>
                <div style={{ fontSize: 15, marginTop: 5, color: "var(--ink)" }}>
                  {infoQ.data.hostname ? (
                    <span className="mono">{infoQ.data.hostname}</span>
                  ) : (
                    <span style={{ color: "var(--ink-muted)" }}>a machine that didn't name itself</span>
                  )}
                </div>
                <div style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 6 }}>
                  expires in {countdown(infoQ.data.expires_at)}
                </div>
              </div>
            )}

            {valid && infoErr && (
              <div
                className="card-amber"
                style={{ padding: "12px 16px", marginTop: 14, fontSize: 13.5, color: "var(--amber-deep)", borderRadius: 12 }}
                role="status"
              >
                {infoErr.status === 410
                  ? "That code has expired. Run the command again in your terminal for a fresh one."
                  : infoErr.status === 404
                    ? "No live sign-in is waiting on that code. Check the characters, or start again in your terminal."
                    : infoErr.message}
              </div>
            )}

            <div style={{ display: "flex", gap: 10, marginTop: 22, flexWrap: "wrap" }}>
              <Pill
                variant="dark"
                size="lg"
                disabled={!valid || busy}
                onClick={() => decide.mutate({ approve: true })}
              >
                {busy ? "…" : "Approve this device"}
              </Pill>
              <Pill
                size="lg"
                disabled={!valid || busy}
                onClick={() => decide.mutate({ approve: false })}
              >
                Deny
              </Pill>
            </div>
          </>
        )}
      </div>

      <div className="card-band" style={{ padding: "20px 24px", marginTop: 20 }}>
        <div style={{ fontSize: 14.5, fontWeight: 600, color: "var(--ink)" }}>
          Why a code, and not a password
        </div>
        <div style={{ fontSize: 13.5, lineHeight: 1.6, color: "var(--ink-body)", marginTop: 8 }}>
          However you sign in here — password, Google — the terminal never has to know.
          It waits with a secret only it holds; your approval is what lets that one
          waiting process, and nothing else, finish the sign-in.
        </div>
      </div>
    </div>
  );
}
