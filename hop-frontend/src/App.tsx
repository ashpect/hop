import { lazy, Suspense, useEffect, useState } from "react";
import { QueryClientProvider } from "@tanstack/react-query";
import { BrowserRouter } from "react-router-dom";
import { FIXTURES } from "./api";
import { AppRoutes } from "./router";
import { ModeContext, detectMode, inApp, type Mode } from "./lib/mode";
import { clerkEnabled } from "./lib/sso";
import { queryClient } from "./lib/queryClient";
import { Toaster } from "./components/Toast";

// Lazy on purpose: with no VITE_CLERK_PUBLISHABLE_KEY this import is never
// evaluated, so the Clerk SDK never enters the bundle the browser runs.
const ClerkRoot = lazy(() => import("./auth/ClerkRoot"));

export default function App() {
  const [mode, setMode] = useState<Mode | null>(null);
  useEffect(() => {
    void detectMode(FIXTURES).then(setMode);
  }, []);
  // The Hop app says when what waits has changed. A page that does not show,
  // such as the closed popover, does not poll, and would open with an old list.
  useEffect(() => {
    const again = () => void queryClient.invalidateQueries();
    window.addEventListener("hop:waiting", again);
    return () => window.removeEventListener("hop:waiting", again);
  }, []);

  if (!mode) return null;
  // Opened from the client's door without its key: the one thing to say. The
  // Hop app's window always has the key, so there it can only be a stale page.
  if (mode.kind === "locked")
    return (
      <main className="page">
        <span className="logo">hop<span>.</span></span>
        <p className="lede">{inApp(mode) ? "Quit hop and open it again." : <>Run <code>hop open</code> to open hop.</>}</p>
      </main>
    );

  const routes = <AppRoutes />;
  return (
    <ModeContext.Provider value={mode}>
      <QueryClientProvider client={queryClient}>
        <BrowserRouter>
          {clerkEnabled && mode.kind === "standalone" ? (
            <Suspense fallback={null}>
              <ClerkRoot>{routes}</ClerkRoot>
            </Suspense>
          ) : (
            routes
          )}
        </BrowserRouter>
        <Toaster />
      </QueryClientProvider>
    </ModeContext.Provider>
  );
}
