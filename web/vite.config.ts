import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Build-time only: production artifacts in dist/ are served by the Go binary
// (`musiclib serve --web-dir web/dist`); no Node runtime in production.
export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: 5173,
    // Dev-only convenience: proxy same-origin /api calls to the local Go API.
    proxy: { '/api': 'http://127.0.0.1:8787' },
  },
  build: { outDir: 'dist', sourcemap: false },
})
