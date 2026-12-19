// Sign in. On its own (05-onboarding.md step 2) the card signs in, or makes
// an account (register, then sign in). When the server says Google sign in is
// on, "Continue with Google" comes first; the server runs Google and comes
// back here, and the steps after it are states of this page (lib/google.ts,
// GoogleSteps.tsx). Through the client the owner is already signed in, so
// this page sends them home. In the Hop app before this Mac is set up (mode
// setup) it is step 1 of 4: signing in through the door registers this Mac,
// or Google in the browser signs in for it, since Google refuses an app's own
// window; then step 2, the hop folder (design: Main, OnbFolder). Steps 3 and
// 4 are /welcome.
import { useEffect, useState } from "react";
import type { ChangeEvent, FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { api } from "../api";
import { ApiError, errorText } from "../api/http";
import type { GoogleSwapResponse, LocalStatus, SetupStatus } from "../api/types";
import { setSession, useSession } from "../lib/auth";
import { GOOGLE_START, startByItself, takeFragment, wholeServer } from "../lib/google";
import { caution } from "../lib/server";
import { useMode } from "../lib/mode";
import { peekNext } from "../lib/next";
import { AuthWaiting, StepCard } from "../components/AuthLayout";
import { FolderLine, LinkButton, MainButton, SecondButton } from "../ui/parts";
import { GoogleMark } from "../ui/marks";
import { BrowserWait, GooglePassword, GoogleUsername } from "./GoogleSteps";

// Back from Google: the hand-over, in memory only, and where the swap is.
type Google = { h: string } & ({ step: "swapping" } | Extract<GoogleSwapResponse, { step: string }>);

export function SignIn() {
  const mode = useMode();
  const session = useSession();
  const [isNew, setNew] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const setup = mode.kind === "setup" ? mode.status : null;
  const alone = mode.kind === "standalone" && !session;
  const [f, setF] = useState({ username: setup?.username ?? "", name: "", email: "", password: "" });
  const [server, setServer] = useState(setup?.server ?? "");
  const [other, setOther] = useState(false);
  const [browser, setBrowser] = useState(setup?.browser);
  const [g, setG] = useState<Google | null>(null);
  const [going, setGoing] = useState(false);

  // Is Google on: this page's own server, or in the Hop app the card's
  // server, asked again after a pause in typing. Never polled.
  const typed = setup ? wholeServer(server) : "";
  const [asked, setAsked] = useState(typed);
  useEffect(() => {
    const t = setTimeout(() => setAsked(typed), 600);
    return () => clearTimeout(t);
  }, [typed]);
  const googleQ = useQuery({
    queryKey: ["google", asked], queryFn: () => api.googleOn(asked), enabled: alone || !!(setup && asked),
    refetchInterval: false, refetchOnWindowFocus: false, staleTime: Infinity,
  });
  const on = googleQ.data?.on === true && asked === typed;

  // Every answer of the swap, from any step: a session goes on to the kept
  // page (the redirect below), a step shows. A refusal of the first post, or
  // a sign in that has ended (410), shows the card in red and forgets the
  // hand-over; any other refusal stays in its step.
  async function swap(h: string, more: { username?: string; password?: string } = {}, first = false) {
    try {
      const r = await api.googleSwap({ handover: h, ...more });
      if ("token" in r) setSession(r);
      else setG({ h, ...r });
    } catch (e) {
      if (!first && !(e instanceof ApiError && e.status === 410)) throw e;
      setG(null);
      setErr(errorText(e));
    }
  }

  // Back from Google, on its own: the address after "#" is read once.
  useEffect(() => {
    if (!alone) return;
    const { handover, say } = takeFragment();
    if (say) setErr(say);
    if (handover) {
      setG({ h: handover, step: "swapping" });
      void swap(handover, {}, true);
    }
  }, [alone]);
  // The Hop app's browser way goes on to Google by itself.
  useEffect(() => {
    if (alone && startByItself(on)) setGoing(true);
  }, [alone, on]);
  // Back from Google with the browser's Back, the page can come back as it was left.
  useEffect(() => {
    const shown = (e: PageTransitionEvent) => e.persisted && setGoing(false);
    window.addEventListener("pageshow", shown);
    return () => window.removeEventListener("pageshow", shown);
  }, []);

  if (!setup && (mode.kind !== "standalone" || session)) return <Navigate to={peekNext()} replace />;
  if (setup?.step === "folder") return <FolderStep s={setup} />;

  // A status of the door: still step 1, with or without a browser sign in;
  // anything else (step 2, or hop running) loads the app again.
  const took = (s: LocalStatus | SetupStatus) => {
    if ("setup" in s && s.setup && s.step !== "folder") setBrowser(s.browser);
    else window.location.assign("/");
  };
  if (setup && browser?.state === "waiting") return <BrowserWait b={browser} step={setup.username ? undefined : 1} took={took} />;

  const toCard = () => {
    setG(null);
    setErr("");
  };
  if (g?.step === "swapping") return <AuthWaiting title="Almost in." line="hop is finishing your Google sign in." />;
  if (g?.step === "username") return <GoogleUsername email={g.email} suggestion={g.suggestion} send={(more) => swap(g.h, more)} back={toCard} />;
  if (g?.step === "password") return <GooglePassword email={g.email} username={g.username} send={(more) => swap(g.h, more)} back={toCard} />;

  // On its own the browser goes to the server's start, which goes on to
  // Google; in the Hop app the door opens the browser at the server.
  async function google() {
    setGoing(true);
    setErr("");
    if (!setup) return window.location.assign(GOOGLE_START);
    try {
      took(await api.setUpBrowser(server.trim()));
    } catch (e) {
      setErr(errorText(e)); // the door's refusals: the address, or a sign in waits already
    }
    setGoing(false);
  }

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
  // why the Hop app asks: a browser sign in that failed, or the door's reason
  const said = (browser?.state === "failed" && browser.message) || setup?.message;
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
      {said && <div className="say-amber" role="status">{said}</div>}

      {on && (
        <div>
          <SecondButton onClick={() => void google()} disabled={going} className="wide-btn" style={{ marginTop: 0 }}>
            <GoogleMark />
            {going ? "Taking you to Google…" : "Continue with Google"}
          </SecondButton>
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
