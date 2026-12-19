// The states of the sign in page around Google (lib/google.ts). On its own,
// after Google: a new person picks a username; the email of an account made
// with a password asks for that password once, to link the two. In the Hop
// app, step 1 while the browser signs in for this Mac.
import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { api } from "../api";
import { errorText } from "../api/http";
import type { LocalStatus, ServerChange, SetupStatus } from "../api/types";
import { StepCard } from "../components/AuthLayout";
import { LinkButton, MainButton } from "../ui/parts";

// The server's rule, so the reader learns it while typing.
const USERNAME_RE = /^[a-z][a-z0-9_-]{2,31}$/;
// Lowercase as they type; anything a username cannot hold becomes a hyphen.
const normalize = (raw: string): string => raw.toLowerCase().replace(/[^a-z0-9_-]+/g, "-").slice(0, 32);

/** sends one step to the swap; a refusal that keeps the step shows in it */
type Send = (more: { username: string } | { password: string }) => Promise<void>;
function useSend(send: Send) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const submit = (more: Parameters<Send>[0]) => async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      await send(more);
    } catch (e2) {
      setErr(errorText(e2)); // a taken or reserved username, a wrong password, too many
      setBusy(false);
    }
  };
  return { busy, err, submit };
}

export function GoogleUsername({ email, suggestion, send, back }: { email: string; suggestion: string; send: Send; back: () => void }) {
  const [name, setName] = useState(suggestion);
  const { busy, err, submit } = useSend(send);
  return (
    <StepCard title="Pick your username." line={`Google told hop who you are: ${email}. Your username is how other people find you on hop.`}>
      <form className="step-form" onSubmit={submit({ username: name })}>
        <div className="step-fields">
          <div>
            <label className="field-label" htmlFor="gs-user">Username</label>
            <input id="gs-user" className="input" value={name} onChange={(e) => setName(normalize(e.target.value))}
              autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} autoFocus required />
            <p className="note" style={{ marginTop: 8 }}>3 to 32 characters, starting with a letter. Lowercase letters, numbers, hyphen and underscore.</p>
          </div>
          {err && <div className="say-red" role="alert">{err}</div>}
        </div>
        <div className="step-acts">
          <MainButton type="submit" disabled={busy || !USERNAME_RE.test(name)}>{busy ? "…" : "Make my account"}</MainButton>
          <LinkButton onClick={back}>Back to sign in</LinkButton>
        </div>
      </form>
    </StepCard>
  );
}

export function GooglePassword({ email, username, send, back }: { email: string; username: string; send: Send; back: () => void }) {
  const [password, setPassword] = useState("");
  const { busy, err, submit } = useSend(send);
  return (
    <StepCard title="You have an account."
      line={`${email} is the email of the hop account ${username}. Type its password once. After that, Continue with Google signs you in to it.`}>
      <form className="step-form" onSubmit={submit({ password })}>
        <div className="step-fields">
          {/* for a password manager: which account this password is of */}
          <input type="text" value={username} autoComplete="username" readOnly hidden />
          <div>
            <label className="field-label" htmlFor="gs-pass">Password</label>
            <input id="gs-pass" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)}
              autoComplete="current-password" autoFocus required />
          </div>
          {err && <div className="say-red" role="alert">{err}</div>}
        </div>
        <div className="step-acts">
          <MainButton type="submit" disabled={busy}>{busy ? "…" : "Sign in"}</MainButton>
          <LinkButton onClick={back}>Back to sign in</LinkButton>
        </div>
      </form>
    </StepCard>
  );
}

/** The Hop app, step 1 by way of the browser: the door opened the sign in
    page of hop init there. The card asks the door every 2 seconds and hands
    each status to took, which goes on by itself once the browser approved. */
export function BrowserWait({ b, step, took }: { b: ServerChange; step?: number; took: (s: LocalStatus | SetupStatus) => void }) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  useEffect(() => {
    const t = setInterval(() => void api.localStatus().then(took, () => {}), 2000); // a missed answer: the next one
    return () => clearInterval(t);
  }, [took]);
  const stop = () => {
    setBusy(true);
    api.stopSetUpBrowser().then(took, (e) => {
      setErr(errorText(e));
      setBusy(false);
    });
  };
  return (
    <StepCard step={step} title="Finish in your browser."
      line={<>Sign in to {b.server} in the browser that opened. Approve only the code <span className="mono">{b.user_code}</span>.</>}>
      {err && <div className="say-red" role="alert">{err}</div>}
      <div className="step-acts">
        {b.verify_url && <a className="link" href={b.verify_url} target="_blank" rel="noreferrer">Open the sign in page</a>}
        <LinkButton disabled={busy} onClick={stop}>Stop waiting</LinkButton>
      </div>
    </StepCard>
  );
}
