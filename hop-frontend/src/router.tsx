import { lazy, Suspense, useEffect } from "react";
import { Navigate, Outlet, Route, Routes, useLocation } from "react-router-dom";
import { useSession } from "./lib/auth";
import { useMode } from "./lib/mode";
import { clearNext, rememberNext, setSignedOut } from "./lib/next";
import { CLAIM_USERNAME_PATH, SSO_CALLBACK_PATH, SSO_FINISH_PATH, clerkEnabled } from "./lib/sso";
import { AuthWaiting } from "./components/AuthLayout";
import { SignIn } from "./pages/SignIn";
import { Busy } from "./pages/Busy";
import { MenuBar } from "./pages/MenuBar";
import { ClaimUsername } from "./pages/ClaimUsername";
import { SsoFinish } from "./pages/SsoFinish";
import { Shell } from "./ui/Shell";
import { Welcome } from "./pages/Welcome";
import { Home } from "./rooms/Home";
import { Requests } from "./rooms/Requests";
import { Resources } from "./rooms/Resources";
import { ResourcePage } from "./rooms/Resource";
import { People } from "./rooms/People";
import { PersonPage } from "./rooms/Person";
import { Rules } from "./rooms/Rules";
import { Activity } from "./rooms/Activity";
import { ExchangePage } from "./rooms/Exchange";
import { DeviceAdd, DevicePage, Devices } from "./rooms/Devices";
import { Settings } from "./rooms/Settings";
import { LearnCustom, LearnHop, LearnSharing } from "./rooms/Learn";

// The only page that imports the Clerk SDK at route level: lazy, so it is
// fetched only when someone comes back from Google.
const SsoCallback = lazy(() => import("./auth/SsoCallback"));
// Approving a device's sign-in is a rare errand reached from a printed address.
const Device = lazy(() => import("./pages/Device").then((m) => ({ default: m.Device })));

/** the rooms need an owner: through the client there is one; on its own the
    app signs in first, and so does the Hop app before this Mac is set up.
    /welcome has no rooms menu; every other page is in the Shell. */
function Protected() {
  const mode = useMode();
  const session = useSession();
  const location = useLocation();
  const out = (mode.kind === "standalone" && !session) || mode.kind === "setup";

  // Landing here signed in means whatever detour was remembered is over.
  useEffect(() => {
    if (session) {
      clearNext();
      setSignedOut(false);
    }
  }, [session]);

  if (out) {
    // Park where they were going (a /device?code=... address) for after sign in.
    rememberNext(location.pathname + location.search);
    return <Navigate to="/signin" replace />;
  }
  return mode.kind === "busy" ? <Busy /> : <Outlet />;
}

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/signin" element={<SignIn />} />
      <Route path="/menu" element={<MenuBar />} />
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
        <Route path="/welcome" element={<Welcome />} />
        <Route element={<Shell />}>
          <Route path="/" element={<Home />} />
          <Route path="/requests" element={<Requests />} />
          <Route path="/resources" element={<Resources />} />
          <Route path="/resources/:id" element={<ResourcePage />} />
          <Route path="/people" element={<People />} />
          <Route path="/people/:username" element={<PersonPage />} />
          <Route path="/rules" element={<Rules />} />
          <Route path="/activity" element={<Activity />} />
          <Route path="/activity/:id" element={<ExchangePage />} />
          <Route path="/devices" element={<Devices />} />
          <Route path="/devices/add" element={<DeviceAdd />} />
          <Route path="/devices/:id" element={<DevicePage />} />
          <Route path="/settings" element={<Settings />} />
          <Route path="/learn/sharing" element={<LearnSharing />} />
          <Route path="/learn/hop" element={<LearnHop />} />
          <Route path="/learn/custom" element={<LearnCustom />} />
          <Route
            path="/device"
            element={
              <Suspense fallback={null}>
                <Device />
              </Suspense>
            }
          />
        </Route>
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
