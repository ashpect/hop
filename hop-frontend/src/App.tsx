import { lazy, Suspense } from "react";
import { QueryClientProvider } from "@tanstack/react-query";
import { BrowserRouter } from "react-router-dom";
import { AppRoutes } from "./router";
import { clerkEnabled } from "./lib/sso";
import { queryClient } from "./lib/queryClient";
import { Toaster } from "./components/Toast";

// Lazy on purpose: with no VITE_CLERK_PUBLISHABLE_KEY this import is never
// evaluated, so the Clerk SDK never enters the bundle the browser runs.
const ClerkRoot = lazy(() => import("./auth/ClerkRoot"));

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        {clerkEnabled ? (
          <Suspense fallback={null}>
            <ClerkRoot>
              <AppRoutes />
            </ClerkRoot>
          </Suspense>
        ) : (
          <AppRoutes />
        )}
      </BrowserRouter>
      <Toaster />
    </QueryClientProvider>
  );
}
