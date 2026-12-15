// AuthLayout: the signed-out frame, the logo and one card on the paper. The
// sign-in page, the Google waiting rooms and /claim-username share it.
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

export function AuthLayout({ children, width = 480 }: { children: ReactNode; width?: number }) {
  return (
    <div className="auth">
      <header className="menu" style={{ borderBottom: 0 }}>
        <Link to="/" className="logo">hop<span>.</span></Link>
      </header>
      <main>
        <div className="auth-card" style={{ width }}>{children}</div>
      </main>
    </div>
  );
}

// AuthWaiting: the pause between "Continue with Google" and landing back
// home. Also the Suspense fallback while the Clerk chunk arrives.
export function AuthWaiting({ title = "One moment.", line, children }: { title?: string; line?: string; children?: ReactNode }) {
  return (
    <AuthLayout width={420}>
      <div className="auth-title" style={{ fontSize: 28 }}>{title}</div>
      {line && <div className="auth-line">{line}</div>}
      <div style={{ display: "flex", alignItems: "center", gap: 9, marginTop: 22 }}>
        <span aria-hidden="true" className="dot amber" />
        <span style={{ fontSize: 13, color: "var(--meta)" }}>working…</span>
      </div>
      {children}
    </AuthLayout>
  );
}
