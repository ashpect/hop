// SignIn — "a normal login, deliberately not the same thing as the AI key."
// Two modes on one warm card: sign in, or create your world (register →
// auto-login). Lands on /home, whose empty states do the onboarding.
//
// When a Clerk key is configured there's a third door: Continue with Google.
// It's lazily imported, so with no key nothing here changes — same card, same
// form, and the Clerk SDK is never fetched.
import { lazy, Suspense, useState } from "react";
import type { FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { login, register } from "../api/auth";
import { apiErrorMessage } from "../lib/api";
import { setSession } from "../lib/auth";
import { clearNext, peekNext } from "../lib/next";
import { clerkEnabled, useClerkState } from "../lib/sso";
import { toast } from "../components/Toast";
import { AuthLayout } from "../components/AuthLayout";
import { Pill } from "../components/ui";

const GoogleButton = lazy(() => import("../auth/GoogleButton"));

function OrRule() {
  return (
    <div
      style={{
        display: "flex",
        alignItems: "center",
        gap: 14,
        margin: "22px 0 2px",
        color: "var(--ink-faint)",
        fontSize: 12,
        letterSpacing: "0.12em",
        textTransform: "uppercase",
        fontWeight: 700,
      }}
    >
      <span style={{ flex: 1, height: 1, background: "var(--line)" }} />
      or
      <span style={{ flex: 1, height: 1, background: "var(--line)" }} />
    </div>
  );
}

export function SignIn() {
  const navigate = useNavigate();
  const clerk = useClerkState();
  const [mode, setMode] = useState<"in" | "new">("in");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [f, setF] = useState({ username: "", name: "", email: "", password: "" });

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      if (mode === "new") {
        await register({
          username: f.username.trim(),
          name: f.name.trim(),
          email: f.email.trim(),
          password: f.password,
        });
      }
      const res = await login({ username: f.username.trim(), password: f.password });
      setSession(res);
      if (mode === "new") toast("Welcome. Your world is yours alone until you say otherwise.", "ok");
      // Back to whatever the route guard interrupted (a /device approval,
      // usually); /home when nothing was interrupted.
      const dest = peekNext();
      clearNext();
      navigate(dest);
    } catch (e) {
      // the server's own words, as they are: a short password (400), a locked name (429)
      setErr(apiErrorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setF((s) => ({ ...s, [k]: e.target.value }));

  return (
    <AuthLayout>
      <div className="serif" style={{ fontWeight: 460, fontSize: 30, lineHeight: 1.15 }}>
        {mode === "in" ? "Welcome back." : "Make your world."}
      </div>
      <div style={{ fontSize: 14.5, color: "var(--ink-mid)", marginTop: 8 }}>
        {mode === "in"
          ? "Your password signs you into this website. Your AI has its own key — neither can do the other's job."
          : "A place only you can open. Grant access to the people you trust, and never an inch past what you set."}
      </div>

      {clerkEnabled && (
        <>
          {/* The broker answered 501 (or worse) on the token exchange — say so
              plainly and leave the password form doing its job. */}
          {clerk.status === "error" && (
            <div
              className="card-amber"
              style={{
                padding: "12px 16px",
                marginTop: 18,
                fontSize: 13.5,
                color: "var(--amber-deep)",
                borderRadius: 12,
              }}
              role="status"
            >
              {clerk.notConfigured
                ? "Google sign-in isn't enabled on this server. Use your username and password below."
                : clerk.message || "Google sign-in didn't complete. Use your username and password below."}
            </div>
          )}
          <Suspense fallback={<div style={{ height: 68 }} />}>
            <GoogleButton busy={clerk.status === "exchanging"} />
          </Suspense>
          {clerk.status === "exchanging" && (
            <div style={{ display: "flex", alignItems: "center", gap: 8, marginTop: 12 }}>
              <span className="dot amber pulse" />
              <span style={{ fontSize: 13, color: "var(--ink-muted)" }}>
                Finishing your Google sign-in…
              </span>
            </div>
          )}
          <OrRule />
        </>
      )}

      <form onSubmit={submit}>
        <label className="field-label" htmlFor="si-user">
          Username
        </label>
        <input id="si-user" className="input" value={f.username} onChange={set("username")} autoComplete="username" required />
        {mode === "new" && (
          <>
            <label className="field-label" htmlFor="si-name">
              Name
            </label>
            <input id="si-name" className="input" value={f.name} onChange={set("name")} autoComplete="name" required />
            <label className="field-label" htmlFor="si-email">
              Email
            </label>
            <input id="si-email" className="input" type="email" value={f.email} onChange={set("email")} autoComplete="email" required />
          </>
        )}
        <label className="field-label" htmlFor="si-pass">
          {mode === "new" ? "Password · at least 8 characters" : "Password"}
        </label>
        {/* the server refuses a shorter one too; sign-in takes any length, for older accounts */}
        <input id="si-pass" className="input" type="password" value={f.password} onChange={set("password")} autoComplete={mode === "new" ? "new-password" : "current-password"} minLength={mode === "new" ? 8 : undefined} required />

        {err && (
          <div className="card-red" style={{ padding: "10px 14px", marginTop: 16, fontSize: 13.5, color: "var(--red)" }} role="alert">
            {err}
          </div>
        )}

        <Pill variant="dark" size="lg" style={{ width: "100%", justifyContent: "center", marginTop: 24 }} disabled={busy} type="submit">
          {busy ? "…" : mode === "in" ? "Sign in" : "Create your world"}
        </Pill>
      </form>

      <div style={{ marginTop: 20, fontSize: 14, color: "var(--ink-muted)", textAlign: "center" }}>
        {mode === "in" ? (
          <>
            New here?{" "}
            <button style={{ color: "var(--terra)", fontWeight: 600 }} onClick={() => setMode("new")}>
              Create your world
            </button>
          </>
        ) : (
          <>
            Already have one?{" "}
            <button style={{ color: "var(--terra)", fontWeight: 600 }} onClick={() => setMode("in")}>
              Sign in
            </button>
          </>
        )}
      </div>
    </AuthLayout>
  );
}
