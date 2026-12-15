// SsoCallback — the route Google returns to. <AuthenticateWithRedirectCallback>
// finishes the handshake (creating the Clerk user on a first visit) and then
// navigates to the redirectUrlComplete we set on the way out. ClerkBridge does
// the hop half; this page only has to look calm while it happens.
import { AuthenticateWithRedirectCallback } from "@clerk/clerk-react";
import { AuthWaiting } from "../components/AuthLayout";
import { SSO_FINISH_PATH } from "../lib/sso";

export default function SsoCallback() {
  return (
    <>
      <AuthenticateWithRedirectCallback
        signInFallbackRedirectUrl={SSO_FINISH_PATH}
        signUpFallbackRedirectUrl={SSO_FINISH_PATH}
      />
      <AuthWaiting title="Coming back." line="Finishing up with Google." />
    </>
  );
}
