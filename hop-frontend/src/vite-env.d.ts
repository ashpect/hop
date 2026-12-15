/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_API_BASE?: string;
  // Clerk publishable key. Unset/empty = Google sign-in is off entirely
  // (no provider, no button, no SDK chunk) — see src/lib/clerk.ts.
  readonly VITE_CLERK_PUBLISHABLE_KEY?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
