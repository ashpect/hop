import { lazy, Suspense, useEffect } from "react";
import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { useSession } from "./lib/auth";
import { clearNext, rememberNext, setSignedOut } from "./lib/next";
import {
  CLAIM_USERNAME_PATH,
  SSO_CALLBACK_PATH,
  SSO_FINISH_PATH,
  clerkEnabled,
} from "./lib/sso";
import { Shell } from "./components/Shell";
import { AuthWaiting } from "./components/AuthLayout";
import { Landing } from "./pages/Landing";
import { SignIn } from "./pages/SignIn";
import { ClaimUsername } from "./pages/ClaimUsername";
import { SsoFinish } from "./pages/SsoFinish";
import { Home } from "./pages/Home";
import { Discover } from "./pages/Discover";
import { People } from "./pages/People";
import { Person } from "./pages/Person";
import { Activity } from "./pages/Activity";
import { Rules } from "./pages/Rules";
import { RulePage } from "./pages/RulePage";
import { Sharing } from "./pages/Sharing";
import { AgentKeys } from "./pages/AgentKeys";

// The only page that imports the Clerk SDK at route level — lazy, so it is
// fetched when (and only when) someone actually comes back from Google.
const SsoCallback = lazy(() => import("./auth/SsoCallback"));

// Approving a terminal's sign-in is a rare errand reached from a printed URL —
// lazy, so the everyday console never pays for it.
const Device = lazy(() => import("./pages/Device").then((m) => ({ default: m.Device })));

function Protected() {
  const session = useSession();
  const location = useLocation();

  // Landing here signed in means whatever detour we remembered is over, and so
  // is a Sign out.
  useEffect(() => {
    if (session) {
      clearNext();
      setSignedOut(false);
    }
  }, [session]);

  if (!session) {
    // Park where they were actually going (e.g. /device?code=HOP-XXXXXX) so
    // signing in doesn't cost them the errand they arrived with. Writing the
    // same value on every render is idempotent, so a double render is harmless.
    // After Sign out it parks nothing until someone signs in (lib/next.ts).
    rememberNext(location.pathname + location.search);
    return <Navigate to="/signin" replace />;
  }
  return <Shell />;
}

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/" element={<Landing />} />
      <Route path="/signin" element={<SignIn />} />
      {/* Google sign-in exists only when a publishable key does — no key, no
          routes, and the app is exactly what it was. */}
      {clerkEnabled && (
        <Route
          path={SSO_CALLBACK_PATH}
          element={
            <Suspense fallback={<AuthWaiting title="Coming back." line="Finishing up with Google." />}>
              <SsoCallback />
            </Suspense>
          }
        />
      )}
      {clerkEnabled && <Route path={SSO_FINISH_PATH} element={<SsoFinish />} />}
      {clerkEnabled && <Route path={CLAIM_USERNAME_PATH} element={<ClaimUsername />} />}
      <Route element={<Protected />}>
        <Route path="/home" element={<Home />} />
        <Route path="/people" element={<People />} />
        <Route path="/people/:username" element={<Person />} />
        <Route path="/discover" element={<Discover />} />
        <Route path="/rules" element={<Rules />} />
        <Route path="/rules/:id" element={<RulePage />} />
        <Route path="/activity" element={<Activity />} />
        <Route path="/sharing" element={<Sharing />} />
        <Route path="/agent" element={<AgentKeys />} />
        <Route
          path="/device"
          element={
            <Suspense fallback={null}>
              <Device />
            </Suspense>
          }
        />
      </Route>
      <Route path="*" element={<Navigate to="/home" replace />} />
    </Routes>
  );
}
