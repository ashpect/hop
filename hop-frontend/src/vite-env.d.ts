/// <reference types="vite/client" />

interface ImportMetaEnv {
  // "1": the app answers from the sample world in memory, with no server.
  readonly VITE_FIXTURES?: string;
  // Where the dev server passes /api on to (vite.config.ts); "Add a device or an agent" names it.
  readonly VITE_API_BASE?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
