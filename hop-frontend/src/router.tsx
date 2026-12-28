import { lazy, Suspense, useEffect, useLayoutEffect } from "react";
import { Navigate, Outlet, Route, Routes, useLocation, useNavigationType } from "react-router-dom";
import { useSession } from "./lib/auth";
import { useMode } from "./lib/mode";
import { clearNext, rememberNext, setSignedOut } from "./lib/next";
import { SignIn } from "./pages/SignIn";
import { Allow } from "./pages/Allow";
import { Download, Landing } from "./pages/Landing";
import { Busy } from "./pages/Busy";
import { MenuBar } from "./pages/MenuBar";
import { Shell } from "./ui/Shell";
import { UpdateHop } from "./ui/UpdateHop";
import { Welcome } from "./pages/Welcome";
import { Home } from "./rooms/Home";
import { Resources } from "./rooms/Resources";
import { AddResources } from "./rooms/AddResources";
import { ResourcePage } from "./rooms/Resource";
import { ProposalPage } from "./rooms/Proposal";
import { People } from "./rooms/People";
import { PersonPage } from "./rooms/Person";
import { Rules } from "./rooms/Rules";
import { Activity } from "./rooms/Activity";
import { ExchangePage } from "./rooms/Exchange";
import { DevicePage, Devices } from "./rooms/Devices";
import { DeviceAdd } from "./rooms/DeviceAdd";
import { Settings } from "./rooms/Settings";
import { LearnCustom, LearnHop, LearnSharing } from "./rooms/Learn";

// Approving a device's sign-in is a rare errand reached from a printed address.
const Device = lazy(() => import("./pages/Device").then((m) => ({ default: m.Device })));

/** the rooms need an owner: through the client there is one; on its own the
    app signs in first, and so does the Hop app before this Mac is set up.
    On its own, signed out, "/" is the landing page instead.
    /welcome and /allow have no rooms menu; every other page is in the Shell. */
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
    if (mode.kind === "standalone" && location.pathname === "/") return <Landing />;
    // Park where they were going (a /device?code=... or /allow?request=... address) for after sign in.
    rememberNext(location.pathname + location.search);
    return <Navigate to="/signin" replace />;
  }
  return mode.kind === "busy" ? <Busy /> : <Outlet />;
}

function Pages() {
  // a page opened by a link starts at its top; Back and Forward keep the place the browser gives them.
  // Only another page: an address that changes on the same one (Show all, a tab) must not scroll
  const { pathname } = useLocation();
  const how = useNavigationType();
  useLayoutEffect(() => {
    if (how !== "POP") window.scrollTo(0, 0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pathname]);
  return (
    <Routes>
      <Route path="/signin" element={<SignIn />} />
      <Route path="/menu" element={<MenuBar />} />
      <Route path="/download" element={<Download />} />
      <Route element={<Protected />}>
        <Route path="/welcome" element={<Welcome />} />
        <Route path="/allow" element={<Allow />} />
        <Route element={<Shell />}>
          <Route path="/" element={<Home />} />
          <Route path="/resources" element={<Resources />} />
          <Route path="/resources/add" element={<AddResources />} />
          <Route path="/resources/:id" element={<ResourcePage />} />
          <Route path="/proposals/:id" element={<ProposalPage />} />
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

/** every page, and Update Hop over each of them in the Hop app's window */
export function AppRoutes() {
  return (
    <>
      <Pages />
      <UpdateHop />
    </>
  );
}
