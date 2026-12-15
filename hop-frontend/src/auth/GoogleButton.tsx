// GoogleButton — our own button, not Clerk's widget. The headless useSignIn()
// hook starts the redirect; the pill, the paper and the type are hop's.
// Lazily imported from SignIn so no key means no SDK in the bundle.
import { useState } from "react";
import { useSignIn } from "@clerk/clerk-react";
import { Pill } from "../components/ui";
import { SSO_CALLBACK_PATH, SSO_FINISH_PATH, setExchangeIdle } from "../lib/sso";

// Clerk's API errors carry a friendlier sentence than Error.message.
function clerkErrorText(e: unknown): string {
  const err = e as { errors?: { longMessage?: string; message?: string }[] };
  const first = err?.errors?.[0];
  if (first) return first.longMessage || first.message || "Google sign-in failed.";
  return e instanceof Error ? e.message : "Google sign-in failed.";
}

function GoogleMark() {
  return (
    <svg width="17" height="17" viewBox="0 0 48 48" aria-hidden="true" focusable="false">
      <path
        fill="#4285F4"
        d="M45.12 24.5c0-1.56-.14-3.06-.4-4.5H24v8.51h11.84c-.51 2.75-2.06 5.08-4.39 6.64v5.52h7.11c4.16-3.83 6.56-9.47 6.56-16.17z"
      />
      <path
        fill="#34A853"
        d="M24 46c5.94 0 10.92-1.97 14.56-5.33l-7.11-5.52c-1.97 1.32-4.49 2.1-7.45 2.1-5.73 0-10.58-3.87-12.31-9.07H4.34v5.7C7.96 41.07 15.4 46 24 46z"
      />
      <path
        fill="#FBBC05"
        d="M11.69 28.18C11.25 26.86 11 25.45 11 24s.25-2.86.69-4.18v-5.7H4.34A21.99 21.99 0 0 0 2 24c0 3.55.85 6.91 2.34 9.88l7.35-5.7z"
      />
      <path
        fill="#EA4335"
        d="M24 10.75c3.23 0 6.13 1.11 8.41 3.29l6.31-6.31C34.91 4.18 29.93 2 24 2 15.4 2 7.96 6.93 4.34 14.12l7.35 5.7c1.73-5.2 6.58-9.07 12.31-9.07z"
      />
    </svg>
  );
}

export default function GoogleButton({ busy: outerBusy }: { busy?: boolean }) {
  const { isLoaded, signIn } = useSignIn();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function go() {
    if (!isLoaded) return;
    setBusy(true);
    setErr("");
    setExchangeIdle(); // clear any notice left by a previous attempt
    try {
      // Leaves the page — Clerk returns to SSO_CALLBACK_PATH, which completes
      // the handshake and parks on SSO_FINISH_PATH while we swap tokens.
      await signIn.authenticateWithRedirect({
        strategy: "oauth_google",
        redirectUrl: SSO_CALLBACK_PATH,
        redirectUrlComplete: SSO_FINISH_PATH,
      });
    } catch (e) {
      setErr(clerkErrorText(e));
      setBusy(false);
    }
  }

  const disabled = !isLoaded || busy || !!outerBusy;

  return (
    <>
      <Pill
        variant="outline"
        size="lg"
        type="button"
        onClick={() => void go()}
        disabled={disabled}
        style={{ width: "100%", justifyContent: "center", marginTop: 22 }}
      >
        <GoogleMark />
        {busy ? "Taking you to Google…" : "Continue with Google"}
      </Pill>
      {err && (
        <div
          className="card-red"
          style={{ padding: "10px 14px", marginTop: 12, fontSize: 13.5, color: "var(--red)" }}
          role="alert"
        >
          {err}
        </div>
      )}
    </>
  );
}
