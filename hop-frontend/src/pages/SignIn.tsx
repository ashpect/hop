// Sign in. On its own (05-onboarding.md step 2) the card signs in, or makes
// an account (register, then sign in); with a Clerk key there is a third
// door, Continue with Google, lazily imported so with no key nothing of Clerk
// loads. Through the client the owner is already signed in, so this page
// sends them home. In the Hop app before this Mac is set up (mode setup) it
// is step 1 of 4: signing in through the door registers this Mac; then step 2,
// the hop folder (design: Main, OnbFolder). Steps 3 and 4 are /welcome.
import { lazy, Suspense, useState } from "react";
import type { ChangeEvent, FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { api } from "../api";
import { errorText } from "../api/http";
import type { SetupStatus } from "../api/types";
import { setSession, useSession } from "../lib/auth";
import { caution } from "../lib/server";
import { useMode } from "../lib/mode";
import { peekNext } from "../lib/next";
import { clerkEnabled, useClerkState } from "../lib/sso";
import { StepCard } from "../components/AuthLayout";
import { FolderLine, LinkButton, MainButton } from "../ui/parts";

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
  if (setup?.step === "folder") return <FolderStep s={setup} />;

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      if (setup) {
        const who = { username: f.username.trim(), password: f.password };
        await api.setUp({ server: server.trim(), ...who, ...(isNew && { new: true, name: f.name.trim(), email: f.email.trim() }) });
        setF((s) => ({ ...s, password: "" })); // the browser keeps no password once the door has it
        window.location.assign("/"); // the door now answers with step 2, or as the client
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

  // someone who comes back to the Hop app: no steps to count
  const back = !!setup?.username && !isNew;
  const set = (k: keyof typeof f) => (e: ChangeEvent<HTMLInputElement>) => setF((s) => ({ ...s, [k]: e.target.value }));
  const field = (id: string, label: string, k: keyof typeof f, more: object) => (
    <div>
      <label className="field-label" htmlFor={id}>{label}</label>
      <input id={id} className="input" value={f[k]} onChange={set(k)} required {...more} />
    </div>
  );

  return (
    <StepCard
      step={setup && !back ? 1 : undefined}
      title={isNew ? "Make your account." : setup && !back ? "Welcome to hop." : "Welcome back."}
      line={isNew ? `Your username is how other people find you${setup ? "" : " on hop"}.`
        : back ? "Sign in to use hop on this Mac." : setup ? "Sign in to set hop up on this Mac." : "Sign in to answer what waits on you."}
    >
      {setup?.message && <div className="say-amber" role="status">{setup.message}</div>}

      {clerkEnabled && !setup && (
        <div>
          {clerk.status === "error" && (
            <div className="say-amber" role="status" style={{ marginBottom: 14 }}>
              {clerk.notConfigured
                ? "Google sign-in is not on for this server. Use your username and password below."
                : clerk.message || "Google sign-in did not finish. Use your username and password below."}
            </div>
          )}
          <Suspense fallback={<div style={{ height: 68 }} />}>
            <GoogleButton busy={clerk.status === "exchanging"} />
          </Suspense>
          <div className="or"><span />or<span /></div>
        </div>
      )}

      <form className="step-form" onSubmit={submit}>
        <div className="step-fields">
          {field("si-user", "Username", "username", { autoComplete: "username" })}
          {isNew && (
            <div className="step-pair">
              {field("si-name", "Name", "name", { autoComplete: "name" })}
              {field("si-email", "Email", "email", { type: "email", autoComplete: "email" })}
            </div>
          )}
          {field("si-pass", isNew ? "Password, at least 8 characters" : "Password", "password",
            { type: "password", autoComplete: isNew ? "new-password" : "current-password", minLength: isNew ? 8 : undefined })}
          {setup && other && (
            <div>
              <label className="field-label" htmlFor="si-server">Server</label>
              <input id="si-server" className="input" inputMode="url" value={server} onChange={(e) => setServer(e.target.value)} autoComplete="url" spellCheck={false} required />
              {caution(server) && <div className="say-amber" role="status">{caution(server)}</div>}
            </div>
          )}
          {err && <div className="say-red" role="alert">{err}</div>}
        </div>
        <div className="step-acts">
          <MainButton type="submit" disabled={busy}>{busy ? "…" : isNew ? "Make my account" : "Sign in"}</MainButton>
          {setup ? (
            <LinkButton onClick={() => setNew(!isNew)}>{isNew ? "I have an account" : "Make an account"}</LinkButton>
          ) : (
            <span className="step-alt">{isNew ? "Already have one?" : "New here?"}<LinkButton onClick={() => setNew(!isNew)}>{isNew ? "Sign in" : "Make an account"}</LinkButton></span>
          )}
          {setup && !other && <button type="button" className="btn-quiet end" onClick={() => setOther(true)}>Another server</button>}
        </div>
      </form>
    </StepCard>
  );
}

/** step 2: where the hop folder goes. Only now does hop touch the Desktop, so
    macOS asks here; "Use this folder" makes it and starts hop on this Mac. */
function FolderStep({ s }: { s: SetupStatus }) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const use = async () => {
    setBusy(true);
    setErr("");
    try {
      await api.setUpFolder();
      window.location.assign("/welcome");
    } catch (e) {
      setErr(errorText(e)); // the door's words: no folder can be taken, or macOS keeps hop out
      setBusy(false);
    }
  };
  return (
    <StepCard step={2} title="Your hop folder." line="The default folder for your shared files and resources. You can move it later in Settings.">
      {s.message && <div className="say-amber" role="status">{s.message}</div>}
      {s.hop_folder && <FolderLine path={s.hop_folder} boxed />}
      {err && <div className="say-red" role="alert">{err}</div>}
      <div className="step-acts">
        <MainButton disabled={busy} onClick={() => void use()}>{busy ? "…" : "Use this folder"}</MainButton>
      </div>
    </StepCard>
  );
}
