// Sign in. On its own (05-onboarding.md step 2) the card signs in, or makes
// an account (register, then sign in). When the server says Google sign in is
// on, "Continue with Google" comes first; the server runs Google and comes
// back here, and the steps after it are states of this page (lib/google.ts,
// GoogleSteps.tsx). Through the client the owner is already signed in, so
// this page sends them home. In the Hop app before this Mac is set up (mode
// setup) it is step 1 of 4: signing in through the door registers this Mac,
// or Google in the browser signs in for it, since Google refuses an app's own
// window; then step 2, the hop folder (design: Main, OnbFolder; another
// folder from the Mac's folder panel is proposed-note-edits.md AFS1). Steps 3
// and 4 are /welcome. In every mode the card ends with "Privacy", the static
// page public/privacy.html, in a tab of its own (in the Hop app, the browser).
// On /allow the same card signs in someone else (pages/Allow.tsx).
import { useEffect, useState } from "react";
import type { ChangeEvent, FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { api } from "../api";
import { errorText } from "../api/http";
import type { FolderPick, LocalStatus, SetupStatus } from "../api/types";
import { clearSession, setSession, useSession } from "../lib/auth";
import { GOOGLE_START, startByItself, swapHandover, takeFragment, wholeServer, type GoogleStep } from "../lib/google";
import { caution } from "../lib/server";
import { askShell, hasShell, useMode } from "../lib/mode";
import { peekNext } from "../lib/next";
import { AuthWaiting, StepCard } from "../components/AuthLayout";
import { FolderLine, LinkButton, MainButton, SecondButton } from "../ui/parts";
import { GoogleMark } from "../ui/marks";
import { BrowserWait, GooglePassword, GoogleUsername } from "./GoogleSteps";

// Back from Google: the hand-over, in memory only, and where the swap is.
type Google = { h: string } & ({ step: "swapping" } | GoogleStep);

/** instead: on /allow, to sign in as someone else than who is signed in now:
    the card's line, their name, and the way back. With a password they stay
    signed in until someone else is; with Google until the browser leaves */
export function SignIn({ instead }: { instead?: { line: string; of: string; back: () => void } }) {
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
    queryKey: ["google", asked], queryFn: () => api.googleOn(asked), enabled: alone || !!instead || !!(setup && asked),
    refetchInterval: false, refetchOnWindowFocus: false, staleTime: Infinity,
  });
  const on = googleQ.data?.on === true && asked === typed;

  // Every answer of the swap, from any step: a session goes on to the kept
  // page (the redirect below), a step shows, or the card again in red.
  async function swap(h: string, more: { username?: string; password?: string } = {}, first = false) {
    const a = await swapHandover(h, more, first);
    if ("session" in a) setSession(a.session);
    else if ("step" in a) setG({ h, ...a.step });
    else {
      setG(null);
      setErr(a.card);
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

  if (!setup && !instead && (mode.kind !== "standalone" || session)) return <Navigate to={peekNext()} replace />;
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
    // who is signed in leaves first: back from Google, the hand-over is read only signed out
    if (instead) clearSession();
    if (!setup) return window.location.assign(GOOGLE_START + (instead ? "?pick=1" : ""));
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
      instead?.back();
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
      title={instead ? "Sign in to hop." : isNew ? "Make your account." : setup && !back ? "Welcome to hop." : "Welcome back."}
      line={instead ? instead.line : isNew ? `Your username is how other people find you${setup ? "" : " on hop"}.`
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
          {field("si-user", "Username", "username", { autoComplete: "username", "data-focus": instead && true })}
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
          {instead ? (
            <button type="button" className="btn-quiet stay" onClick={instead.back}>Stay as {instead.of}</button>
          ) : setup ? (
            <LinkButton onClick={() => setNew(!isNew)}>{isNew ? "I have an account" : "Make an account"}</LinkButton>
          ) : (
            <span className="step-alt">{isNew ? "Already have one?" : "New here?"}<LinkButton onClick={() => setNew(!isNew)}>{isNew ? "Sign in" : "Make an account"}</LinkButton></span>
          )}
          {setup && !other && <button type="button" className="btn-quiet end" onClick={() => setOther(true)}>Another server</button>}
        </div>
      </form>
      {!instead && <a className="step-foot" href="/privacy.html" target="_blank" rel="noreferrer">Privacy</a>}
    </StepCard>
  );
}

/** step 2: where the hop folder goes. Only now does hop touch the Desktop, so
    macOS asks here. In the Hop app the folder card and "Use another folder"
    open the Mac's folder panel, and the door checks the folder picked; "Use
    this folder" takes the folder as it is (making it when it is not there)
    and starts hop on this Mac. */
function FolderStep({ s: first }: { s: SetupStatus }) {
  const [s, setS] = useState(first);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const use = async () => {
    setBusy(true);
    setErr("");
    try {
      await api.setUpFolder();
      window.location.assign("/welcome");
    } catch (e) {
      setErr(errorText(e)); // the door's words, such as macOS keeping hop out
      setBusy(false);
    }
  };
  return <FolderCard s={s} err={err} busy={busy} use={() => void use()} pick={hasShell() ? () => void pickFolder(setS, setErr) : undefined} />;
}

/** the folder card and "Use another folder": the Mac's folder panel, then
    the door's step 2 for the folder picked, or its words for why not */
export async function pickFolder(setS: (s: SetupStatus) => void, setErr: (e: string) => void) {
  const r = await askShell<FolderPick>({ ask: "folder" });
  if (!r?.path) return;
  setErr("");
  try {
    setS(await api.chooseSetUpFolder(r.path));
  } catch (e) {
    setErr(errorText(e)); // why the door refuses the folder picked
  }
}

/** step 2 as it shows; pick only in the Hop app, where the folder panel is */
export function FolderCard({ s, err, busy, use, pick }: { s: SetupStatus; err: string; busy: boolean; use: () => void; pick?: () => void }) {
  const n = s.items ?? 0;
  const about = !s.found ? "hop makes this folder."
    : n === 0 ? "This folder is already on your Mac. It holds nothing yet."
    : n === 1 ? "This folder is already on your Mac, with 1 item."
    : `This folder is already on your Mac, with ${n} items.`;
  // Every action starts on (decision 37), so the owner is told here, before the folder is taken.
  const said = `${about} The people you connect to can see what is in it and request it. Nothing is given until you allow it.`;
  return (
    <StepCard step={2} title="Your hop folder." line="The default folder for your shared files and resources. You can move it later in Settings.">
      {s.message && <div className="say-amber" role="status">{s.message}</div>}
      {s.hop_folder && (
        <div className="step-folder">
          <FolderLine path={s.hop_folder} boxed pick={pick} disabled={busy} />
          {!s.message && <p className="note">{said}</p>}
        </div>
      )}
      {err && <div className="say-red" role="alert">{err}</div>}
      <div className="step-acts">
        <MainButton disabled={busy} onClick={use}>{busy ? "…" : "Use this folder"}</MainButton>
        {pick && <SecondButton disabled={busy} onClick={pick}>Use another folder</SecondButton>}
      </div>
    </StepCard>
  );
}
