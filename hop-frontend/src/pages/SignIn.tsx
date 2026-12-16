// Sign in, for when the app runs on its own (05-onboarding.md step 2). Two
// modes on one card: sign in, or make an account (register, then sign in).
// With a Clerk key there is a third door, Continue with Google, lazily
// imported so with no key nothing of Clerk loads. Through the client the
// owner is already signed in, so this page sends them home. In the Hop app
// before this Mac is set up (mode setup) the same card signs in through the
// door, which registers the Mac and makes its hop folder (05 steps 2 and 3).
import { lazy, Suspense, useState } from "react";
import type { ChangeEvent, FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { api } from "../api";
import { errorText } from "../api/http";
import { setSession, useSession } from "../lib/auth";
import { caution, homeWords, setupFolder } from "../lib/server";
import { useMode } from "../lib/mode";
import { peekNext } from "../lib/next";
import { clerkEnabled, useClerkState } from "../lib/sso";
import { AuthLayout } from "../components/AuthLayout";
import { MainButton } from "../ui/parts";

const GoogleButton = lazy(() => import("../auth/GoogleButton"));

export function SignIn() {
  const mode = useMode();
  const session = useSession();
  const clerk = useClerkState();
  const [isNew, setNew] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const setup = mode.kind === "setup" ? mode.status : null;
  const [f, setF] = useState({ username: setup?.username ?? "", name: "", email: "", password: "" });
  const [server, setServer] = useState(setup?.server ?? "");
  const [other, setOther] = useState(false);

  if (!setup && (mode.kind !== "standalone" || session)) return <Navigate to={peekNext()} replace />;

  const folder = setup && setupFolder(setup, f.username, server, isNew);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      if (setup) {
        const who = { username: f.username.trim(), password: f.password };
        await api.setUp({ server: server.trim(), ...who, ...(isNew && { new: true, name: f.name.trim(), email: f.email.trim() }) });
        setF((s) => ({ ...s, password: "" })); // the browser keeps no password once the door has it
        window.location.assign("/"); // set up: the door now answers as the client
        return;
      }
      if (isNew) await api.register({ username: f.username.trim(), name: f.name.trim(), email: f.email.trim(), password: f.password });
      // Signed in, this page sends the owner on to whatever the route guard
      // interrupted (a /device approval, usually), or home.
      setSession(await api.login({ username: f.username.trim(), password: f.password }));
    } catch (e2) {
      setErr(errorText(e2)); // the server's own words: a short password, a taken name
    } finally {
      setBusy(false);
    }
  }

  const set = (k: keyof typeof f) => (e: ChangeEvent<HTMLInputElement>) => setF((s) => ({ ...s, [k]: e.target.value }));

  return (
    <AuthLayout>
      <div className="auth-title">{isNew ? "Make your account." : setup ? "Welcome to hop." : "Welcome back."}</div>
      <div className="auth-line">
        {isNew ? "Your username is how other people find you on hop." : setup ? "Sign in to set hop up on this Mac." : "Sign in to answer what waits on you."}
      </div>
      {setup?.message && <div className="say-amber" role="status">{setup.message}</div>}

      {clerkEnabled && !setup && (
        <>
          {clerk.status === "error" && (
            <div className="say-amber" role="status">
              {clerk.notConfigured
                ? "Google sign-in is not on for this server. Use your username and password below."
                : clerk.message || "Google sign-in did not finish. Use your username and password below."}
            </div>
          )}
          <Suspense fallback={<div style={{ height: 68 }} />}>
            <GoogleButton busy={clerk.status === "exchanging"} />
          </Suspense>
          <div className="or"><span />or<span /></div>
        </>
      )}

      <form onSubmit={submit}>
        <label className="field-label" htmlFor="si-user">Username</label>
        <input id="si-user" className="input" value={f.username} onChange={set("username")} autoComplete="username" required />
        {isNew && (
          <>
            <label className="field-label" htmlFor="si-name">Name</label>
            <input id="si-name" className="input" value={f.name} onChange={set("name")} autoComplete="name" required />
            <label className="field-label" htmlFor="si-email">Email</label>
            <input id="si-email" className="input" type="email" value={f.email} onChange={set("email")} autoComplete="email" required />
          </>
        )}
        <label className="field-label" htmlFor="si-pass">{isNew ? "Password, at least 8 characters" : "Password"}</label>
        <input id="si-pass" className="input" type="password" value={f.password} onChange={set("password")}
          autoComplete={isNew ? "new-password" : "current-password"} minLength={isNew ? 8 : undefined} required />
        {err && <div className="say-red" role="alert">{err}</div>}
        <MainButton type="submit" className="wide-btn" disabled={busy}>
          {busy ? "…" : isNew ? "Make my account" : "Sign in"}
        </MainButton>
      </form>

      {setup && (
        <div className="setup-notes">
          <p>This Mac becomes one of your devices{folder && <>, with its hop folder at <span className="mono">{homeWords(folder)}</span></>}. Nothing is shared until you switch it on.</p>
          {other ? (
            <>
              <label className="field-label" htmlFor="si-server">Server address</label>
              <input id="si-server" className="input" inputMode="url" value={server} onChange={(e) => setServer(e.target.value)} autoComplete="url" spellCheck={false} required />
              {caution(server) && <div className="say-amber" role="status">{caution(server)}</div>}
            </>
          ) : (
            <p>
              On {hostOf(server)}{" "}
              <button type="button" className="link small" onClick={() => setOther(true)}>Use another server</button>
            </p>
          )}
        </div>
      )}

      <div className="switch-mode">
        {isNew ? "Already have one? " : "New here? "}
        <button type="button" onClick={() => setNew(!isNew)}>{isNew ? "Sign in" : "Make an account"}</button>
      </div>
    </AuthLayout>
  );
}

/** "hop.ashpect.me" for https://hop.ashpect.me */
function hostOf(address: string): string {
  try {
    return new URL(address).host || address;
  } catch {
    return address;
  }
}
