import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// In development, Vite serves the UI on :5173 and proxies /api to the Go backend.
// `npm run build` writes into the Go `web` package, which embeds it in prod builds.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      // 127.0.0.1, not localhost: Node may resolve localhost to ::1, and the
      // backend listens on IPv4 loopback only.
      '/api': 'http://127.0.0.1:8080',
    },
  },
  build: {
    outDir: '../backend/internal/web/dist',
    emptyOutDir: true,
  },
});
