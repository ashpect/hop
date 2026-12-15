// ClerkBridge — the seam between "signed into Google" and "signed into hop".
// It renders nothing. It watches for a live Clerk session with no hop session
// and trades one for the other exactly once per page load, wherever the user
// happens to be standing (the OAuth callback, a reload, a deep link).
//
// Doing it here rather than on the callback page removes the race between
// Clerk's own post-callback redirect and ours: whichever navigation lands last,
// /sso-finish resolves to the same place.
import { useEffect, useRef } from "react";
import { useAuth, useUser } from "@clerk/clerk-react";
import { useLocation, useNavigate } from "react-router-dom";
import { clerkExchange } from "../api/auth";
import { ApiError, apiErrorMessage } from "../lib/api";
import { setSession, useSession } from "../lib/auth";
import {
  AUTH_PATHS,
  CLAIM_USERNAME_PATH,
  isSigningOut,
  registerClerkSignOut,
  setExchangeError,
  setExchangeIdle,
  setExchanging,
  setSignupToken,
  suggestUsername,
} from "../lib/sso";

export function ClerkBridge() {
  const { isLoaded, isSignedIn, getToken, signOut } = useAuth();
  const { user } = useUser();
  const hopSession = useSession();
  const navigate = useNavigate();
  const location = useLocation();
  // One exchange per page load. A second attempt would only mint a second
  // signup token, and StrictMode's double-effect must not trigger one.
  const attempted = useRef(false);

  // Let Shell's "Sign out" reach Clerk without importing the SDK.
  useEffect(() => {
    registerClerkSignOut(() => signOut({ redirectUrl: "/signin" }));
    return () => registerClerkSignOut(null);
  }, [signOut]);

  useEffect(() => {
    if (!isLoaded || !isSignedIn) return;
    if (hopSession || isSigningOut() || attempted.current) return;
    attempted.current = true;

    // Only steer the reader when they're already in the sign-in flow; a silent
    // resume elsewhere (say, the landing page) should stay where it is.
    const steer = AUTH_PATHS.includes(location.pathname);

    void (async () => {
      setExchanging();
      try {
        const clerkToken = await getToken();
        if (!clerkToken) throw new Error("Google sign-in returned no session token.");
        const res = await clerkExchange({ clerk_token: clerkToken });
        if (res.needs_username) {
          // First time here. Keep the ticket in memory and go name yourself —
          // this one is not optional, so we navigate from anywhere.
          setSignupToken(
            res.signup_token,
            suggestUsername(user?.primaryEmailAddress?.emailAddress, user?.username),
            user?.fullName?.trim() ?? "",
          );
          navigate(CLAIM_USERNAME_PATH, { replace: true });
          return;
        }
        setSession(res);
        setExchangeIdle();
        if (steer) navigate("/home", { replace: true });
      } catch (e) {
        const status = e instanceof ApiError ? e.status : 0;
        setExchangeError(apiErrorMessage(e), status === 501);
        // Land the reader on the page that shows the notice, then drop the
        // Clerk session so the button is clickable again rather than erroring
        // with "already signed in".
        navigate("/signin", { replace: true });
        void signOut({ redirectUrl: "/signin" });
      }
    })();
  }, [isLoaded, isSignedIn, hopSession, getToken, signOut, user, navigate, location.pathname]);

  return null;
}
