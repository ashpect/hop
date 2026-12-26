import { QueryClient } from "@tanstack/react-query";

// The app's one query cache. lib/auth.ts clears it when the session ends or
// changes hands, so the next person to sign in never sees the last one's data.
// Every query polls every 5 seconds while the page is in view: that is how
// what waits on the owner (the badge, the cards) appears without a reload,
// and how an answer given on another device shows here (decision 24).
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: false, // plain-text errors are answers, not transient failures
      refetchOnWindowFocus: true,
      refetchInterval: 5000,
    },
  },
});
// what the owner wrote and picked on a card outlives a long look elsewhere: a
// proposal may come, and its box be filled, while no page shows it (lib/claudeBox.ts)
queryClient.setQueryDefaults(["box"], { gcTime: Infinity });
