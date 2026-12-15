/// <reference types="vite/client" />

interface ImportMetaEnv {
  // "1": the app answers from the sample world in memory, with no server.
  readonly VITE_FIXTURES?: string;
  // Where the dev server passes /api on to (vite.config.ts); "Add a device" names it.
  readonly VITE_API_BASE?: string;
  // Clerk publishable key. Unset or empty: Google sign-in is off entirely
  // (no provider, no button, no SDK chunk). See src/lib/sso.ts.
  readonly VITE_CLERK_PUBLISHABLE_KEY?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
