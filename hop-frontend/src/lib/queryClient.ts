import { QueryClient } from "@tanstack/react-query";

// The app's one query cache. lib/auth.ts clears it when the session ends or
// changes hands, so the next person to sign in never sees the last one's data.
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: false, // plain-text errors are answers, not transient failures
      refetchOnWindowFocus: false,
    },
  },
});
