import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// In development, Vite serves the UI on :5173 and proxies /api to the Go backend.
// `npm run build` writes into the Go `web` package, which embeds it in prod builds.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://localhost:8080',
    },
  },
  build: {
    outDir: '../backend/internal/web/dist',
    emptyOutDir: true,
  },
});
