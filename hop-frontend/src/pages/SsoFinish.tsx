// SsoFinish — the waiting room Clerk drops us in after the OAuth handshake.
// It holds no Clerk code at all: it just watches the two stores and resolves
// to wherever the exchange landed. That makes the redirect race harmless —
// if ClerkBridge navigated first we never render; if Clerk's own redirect
// landed last, this page forwards to the same destination.
import { useEffect, useState } from "react";
import { Link, Navigate } from "react-router-dom";
import { AuthLayout, AuthWaiting } from "../components/AuthLayout";
import { useSession } from "../lib/auth";
import { peekNext } from "../lib/next";
import { CLAIM_USERNAME_PATH, useClerkState } from "../lib/sso";

// If Clerk parked us here without a session (an instance that demands extra
// sign-up fields, a dropped network), don't spin forever.
const GIVE_UP_MS = 15000;

export function SsoFinish() {
  const session = useSession();
  const clerk = useClerkState();
  const [gaveUp, setGaveUp] = useState(false);

  useEffect(() => {
    const t = setTimeout(() => setGaveUp(true), GIVE_UP_MS);
    return () => clearTimeout(t);
  }, []);

  // Where the guard was taking them before Google intervened (peek, not
  // consume — the protected route clears it once we actually land).
  if (session) return <Navigate to={peekNext()} replace />;
  if (clerk.hasSignupToken) return <Navigate to={CLAIM_USERNAME_PATH} replace />;
  if (clerk.status === "error") return <Navigate to="/signin" replace />;

  if (gaveUp) {
    return (
      <AuthLayout width={420}>
        <div className="serif" style={{ fontWeight: 460, fontSize: 28, lineHeight: 1.15 }}>
          That took too long.
        </div>
        <div style={{ fontSize: 14.5, color: "var(--ink-mid)", marginTop: 8 }}>
          Google sign-in didn't come back. Nothing was created — try again, or use
          a password.
        </div>
        <Link
          to="/signin"
          className="pill dark lg"
          style={{ width: "100%", justifyContent: "center", marginTop: 24 }}
        >
          Back to sign in
        </Link>
      </AuthLayout>
    );
  }

  return <AuthWaiting title="Almost in." line="Handing your Google sign-in to hop." />;
}
