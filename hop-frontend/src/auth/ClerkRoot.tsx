// ClerkRoot — the provider, mounted ONLY when a publishable key exists, and
// lazily imported so that with no key the SDK is never even fetched. It sits
// INSIDE <BrowserRouter> on purpose: routerPush/routerReplace hand Clerk our
// router, so its own redirects (callback completion, sign-out) are client-side
// navigations — no reload, and the in-memory signup token survives them.
import type { ReactNode } from "react";
import { useCallback } from "react";
import { ClerkProvider } from "@clerk/clerk-react";
import { useNavigate } from "react-router-dom";
import { CLERK_PUBLISHABLE_KEY } from "../lib/sso";
import { ClerkBridge } from "./ClerkBridge";

export default function ClerkRoot({ children }: { children: ReactNode }) {
  const navigate = useNavigate();
  const routerPush = useCallback((to: string) => navigate(to), [navigate]);
  const routerReplace = useCallback(
    (to: string) => navigate(to, { replace: true }),
    [navigate],
  );

  return (
    <ClerkProvider
      publishableKey={CLERK_PUBLISHABLE_KEY}
      routerPush={routerPush}
      routerReplace={routerReplace}
      signInUrl="/signin"
      afterSignOutUrl="/signin"
    >
      <ClerkBridge />
      {children}
    </ClerkProvider>
  );
}
