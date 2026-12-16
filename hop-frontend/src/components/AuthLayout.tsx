// AuthLayout: the signed-out frame, the logo and one card on the paper. The
// Google waiting rooms and /claim-username share it. StepCard is the card of
// sign in and of setting up the Hop app (design: Main, OnbFolder, OnbAgent,
// OnbReady): "Step n of 4" in the Hop app, the title and its one line.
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

export function StepCard({ step, title, line, children }: { step?: number; title: string; line: string; children: ReactNode }) {
  return (
    <div className="auth">
      <header className="menu" style={{ borderBottom: 0 }}>
        <Link to="/" className="logo">hop<span>.</span></Link>
      </header>
      <main className="top">
        <section aria-label={title} className="step-card">
          <div className="step-top">
            {step && <span className="label">Step {step} of 4</span>}
            <h1 className="h1">{title}</h1>
            <p className="lede">{line}</p>
          </div>
          {children}
        </section>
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
