/// <reference types="vitest/config" />
import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'

// The app calls /api on its own origin (src/api/http.ts). In dev that origin
// is this server, which passes /api and /connect.txt, which the app links to,
// on to the hop server at VITE_API_BASE.
// VITE_FIXTURES=1 needs no server: the app answers from the sample world.
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')
  const hop = { target: env.VITE_API_BASE || 'http://127.0.0.1:3931', changeOrigin: true }
  const api = { '/api': hop, '/connect.txt': hop }
  return {
    plugins: [react()],
    server: {
      host: '127.0.0.1',
      port: env.VITE_PORT ? Number(env.VITE_PORT) : 5191,
      strictPort: true,
      proxy: api,
    },
    preview: { host: '127.0.0.1', proxy: api },
    // hop.css as it is, for the tests that read a rule of it (Learn.test.tsx)
    test: { include: ['src/**/*.test.{ts,tsx}'], css: { include: [/hop\.css/] } },
  }
})
