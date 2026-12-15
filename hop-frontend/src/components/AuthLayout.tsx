// AuthLayout — the signed-out frame: bare wordmark, one warm card centred on
// the paper. Lifted verbatim out of SignIn so the sign-in page, the OAuth
// waiting rooms and /claim-username are the same room, not lookalikes.
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

export function AuthLayout({
  children,
  width = 480,
}: {
  children: ReactNode;
  width?: number;
}) {
  return (
    <div style={{ minHeight: "100vh", display: "flex", flexDirection: "column" }}>
      <header
        className="topbar"
        style={{ borderBottom: "none", background: "transparent", position: "static" }}
      >
        <Link to="/" className="wordmark">
          hop<b>.</b>
        </Link>
      </header>
      <main
        style={{
          flex: 1,
          display: "flex",
          alignItems: "center",
          justifyContent: "center",
          padding: 24,
        }}
      >
        <div
          className="card"
          style={{
            width,
            maxWidth: "100%",
            padding: "40px 44px",
            boxShadow: "var(--shadow-pop)",
          }}
        >
          {children}
        </div>
      </main>
    </div>
  );
}

// AuthWaiting — the held breath between "Continue with Google" and landing
// back home. Also the Suspense fallback while the Clerk chunk arrives.
export function AuthWaiting({
  title = "One moment.",
  line,
  children,
}: {
  title?: string;
  line?: string;
  children?: ReactNode;
}) {
  return (
    <AuthLayout width={420}>
      <div className="serif" style={{ fontWeight: 460, fontSize: 28, lineHeight: 1.15 }}>
        {title}
      </div>
      {line && (
        <div style={{ fontSize: 14.5, color: "var(--ink-mid)", marginTop: 8 }}>{line}</div>
      )}
      <div style={{ display: "flex", alignItems: "center", gap: 9, marginTop: 22 }}>
        <span className="dot amber pulse" />
        <span style={{ fontSize: 13, color: "var(--ink-muted)" }}>working…</span>
      </div>
      {children}
    </AuthLayout>
  );
}
