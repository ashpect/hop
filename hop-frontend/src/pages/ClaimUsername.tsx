// ClaimUsername — the one extra step a first-time Google user gets. Google
// gave us a person; hop needs a NAME, because a name is how someone else's
// agent addresses you ("ask @maya for her calendar"). One field, then home.
//
// Reachable only while a signup_token sits in memory (never localStorage);
// without one this page bounces rather than pretending.
import { useState } from "react";
import type { FormEvent } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { clerkComplete } from "../api/auth";
import { apiErrorMessage } from "../lib/api";
import { setSession, useSession } from "../lib/auth";
import { clearNext, peekNext } from "../lib/next";
import {
  clearSignupToken,
  getDisplayName,
  getSignupToken,
  getUsernameHint,
  useClerkState,
} from "../lib/sso";
import { AuthLayout } from "../components/AuthLayout";
import { toast } from "../components/Toast";
import { Badge, Pill } from "../components/ui";

// The server's rule, mirrored so the reader learns it while typing instead of
// on submit. Keep in sync with the broker's username validation.
export const USERNAME_RE = /^[a-z][a-z0-9_-]{2,31}$/;

// Lowercase as they type; anything the name can't contain becomes a hyphen, so
// a pasted "Maya.Rao@…" turns into something legal instead of silently dying.
function normalize(raw: string): string {
  return raw.toLowerCase().replace(/[^a-z0-9_-]+/g, "-").slice(0, 32);
}

export function ClaimUsername() {
  const session = useSession();
  const clerk = useClerkState();
  const navigate = useNavigate();
  const [name, setName] = useState(() => getUsernameHint());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const valid = USERNAME_RE.test(name);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!valid || busy) return;
    const token = getSignupToken();
    if (!token) {
      setErr("That sign-up link expired. Start again with Google.");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      const fullName = getDisplayName();
      const res = await clerkComplete({
        signup_token: token,
        username: name,
        ...(fullName ? { name: fullName } : {}),
      });
      setSession(res); // hop session FIRST, then drop the one-time ticket
      clearSignupToken();
      toast("Welcome. Your world is yours alone until you say otherwise.", "ok");
      const dest = peekNext();
      clearNext();
      navigate(dest, { replace: true });
    } catch (e2) {
      // 400s explain themselves (reserved, taken, wrong shape) — show as-is.
      setErr(apiErrorMessage(e2));
      setBusy(false);
    }
  }

  // No ticket: either we're already in (finished a moment ago) or someone typed
  // the URL. Either way, don't render a form that can't submit.
  if (!clerk.hasSignupToken) {
    return <Navigate to={session ? "/home" : "/signin"} replace />;
  }

  return (
    <AuthLayout>
      <div className="serif" style={{ fontWeight: 460, fontSize: 30, lineHeight: 1.15 }}>
        Pick your name.
      </div>
      <div style={{ fontSize: 14.5, color: "var(--ink-mid)", marginTop: 8 }}>
        Google told us who you are. hop needs what to call you — this is the handle
        other people (and their agents) use to reach you. It's the last step.
      </div>

      <form onSubmit={submit}>
        <label className="field-label" htmlFor="cu-name">
          Your hop name
        </label>
        <input
          id="cu-name"
          className="input"
          value={name}
          onChange={(e) => setName(normalize(e.target.value))}
          placeholder="maya"
          autoComplete="username"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          autoFocus
          required
        />

        <div
          style={{
            display: "flex",
            alignItems: "flex-start",
            gap: 8,
            marginTop: 10,
            fontSize: 13,
            color: "var(--ink-muted)",
          }}
        >
          {name && <Badge kind={valid ? "ok" : "no"} />}
          <span>
            3–32 characters, starting with a letter. Lowercase letters, numbers,
            hyphen and underscore.
          </span>
        </div>

        {valid && (
          <div
            className="card-band"
            style={{ padding: "14px 18px", marginTop: 14 }}
          >
            <div className="eyebrow">How people will reach you</div>
            <div className="serif" style={{ fontSize: 18, marginTop: 5, color: "var(--ink)" }}>
              “hop over to <b>@{name}</b> — you free on Friday?”
            </div>
          </div>
        )}

        {err && (
          <div
            className="card-red"
            style={{ padding: "10px 14px", marginTop: 16, fontSize: 13.5, color: "var(--red)" }}
            role="alert"
          >
            {err}
          </div>
        )}

        <Pill
          variant="dark"
          size="lg"
          type="submit"
          disabled={!valid || busy}
          style={{ width: "100%", justifyContent: "center", marginTop: 24 }}
        >
          {busy ? "…" : "Make it mine"}
        </Pill>
      </form>
    </AuthLayout>
  );
}
