// ClaimUsername: the one extra step a first-time Google user gets. Google
// gave a person; hop needs a username, because that is how other people find
// them. One field, then home. Reachable only while a signup token sits in
// memory (never localStorage); without one this page sends them on.
import { useState } from "react";
import type { FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { api } from "../api";
import { errorText } from "../api/http";
import { setSession, useSession } from "../lib/auth";
import { peekNext } from "../lib/next";
import { clearSignupToken, getDisplayName, getSignupToken, getUsernameHint, useClerkState } from "../lib/sso";
import { AuthLayout } from "../components/AuthLayout";
import { MainButton } from "../ui/parts";

// The server's rule, so the reader learns it while typing.
export const USERNAME_RE = /^[a-z][a-z0-9_-]{2,31}$/;

// Lowercase as they type; anything a username cannot hold becomes a hyphen.
const normalize = (raw: string): string => raw.toLowerCase().replace(/[^a-z0-9_-]+/g, "-").slice(0, 32);

export function ClaimUsername() {
  const session = useSession();
  const clerk = useClerkState();
  const [name, setName] = useState(() => getUsernameHint());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const valid = USERNAME_RE.test(name);

  // No ticket: either just finished (signed in) or someone typed the address.
  if (!clerk.hasSignupToken) return <Navigate to={session ? peekNext() : "/signin"} replace />;

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!valid || busy) return;
    const token = getSignupToken();
    if (!token) return setErr("That sign-up link expired. Start again with Google.");
    setBusy(true);
    setErr("");
    try {
      const full = getDisplayName();
      setSession(await api.clerkComplete({ signup_token: token, username: name, ...(full ? { name: full } : {}) }));
      clearSignupToken(); // the session first, then drop the one-time ticket
    } catch (e2) {
      setErr(errorText(e2)); // taken, reserved, wrong shape: the server says which
      setBusy(false);
    }
  }

  return (
    <AuthLayout>
      <div className="auth-title">Pick your username.</div>
      <div className="auth-line">Google told hop who you are. Your username is how other people find you. It is the last step.</div>
      <form onSubmit={submit}>
        <label className="field-label" htmlFor="cu-name">Your username</label>
        <input id="cu-name" className="input" value={name} onChange={(e) => setName(normalize(e.target.value))} placeholder="maya"
          autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} autoFocus required />
        <div className="note" style={{ marginTop: 10, fontSize: 13 }}>
          3 to 32 characters, starting with a letter. Lowercase letters, numbers, hyphen and underscore.
        </div>
        {err && <div className="say-red" role="alert">{err}</div>}
        <MainButton type="submit" className="wide-btn" disabled={!valid || busy}>{busy ? "…" : "Make it mine"}</MainButton>
      </form>
    </AuthLayout>
  );
}
