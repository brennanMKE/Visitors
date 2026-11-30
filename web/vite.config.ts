import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// `npm run dev` proxies everything but the SPA's own files to the Go server,
// which must be running (and signed in to) on :8080.
const backend = 'http://127.0.0.1:8080';

export default defineConfig({
  plugins: [svelte()],
  // emptyOutDir removes dist/.gitkeep; `make build` puts it back.
  build: { outDir: 'dist', emptyOutDir: true, assetsInlineLimit: 0 },
  server: {
    proxy: {
      '/api': backend,
      '/auth': backend,
      '/reports': backend,
    },
  },
});
