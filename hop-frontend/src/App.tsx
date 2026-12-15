import { lazy, Suspense, useEffect, useState } from "react";
import { QueryClientProvider } from "@tanstack/react-query";
import { BrowserRouter } from "react-router-dom";
import { FIXTURES } from "./api";
import { AppRoutes } from "./router";
import { ModeContext, detectMode, type Mode } from "./lib/mode";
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

  if (!mode) return null;
  // Opened from the client's door without `hop open`: the one thing to say.
  if (mode.kind === "locked")
    return (
      <main className="page">
        <span className="logo">hop<span>.</span></span>
        <p className="lede">Run <code>hop open</code> to open hop.</p>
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
