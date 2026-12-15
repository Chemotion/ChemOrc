import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

// https://vite.dev/config/
export default defineConfig({
  plugins: [svelte()],
  server: {
    proxy: {
      '/api': {
        // must match the GUI server default port (cli/gui.go --port default)
        target: 'http://127.0.0.1:24366',
        // keep the browser's Host: the server only accepts its own origin
        // (Origin == Host, api/csrf.go), and Origin stays the dev server's
        changeOrigin: false,
        // the console is a websocket under /api
        ws: true,
      },
      // the tools' pages, served by the GUI server (api/tool-proxy.go)
      '/dozzle': { target: 'http://127.0.0.1:24366', changeOrigin: false, ws: true },
      '/goaccess': { target: 'http://127.0.0.1:24366', changeOrigin: false, ws: true },
      '/glances': { target: 'http://127.0.0.1:24366', changeOrigin: false, ws: true },
      '/traefik': { target: 'http://127.0.0.1:24366', changeOrigin: false },
    }
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test-setup.js'],
    // e2e/ holds Playwright specs (real-browser, run via `npm run test:e2e`),
    // not vitest tests — exclude so vitest doesn't try to collect them.
    exclude: ['e2e/**', 'node_modules/**']
  },
  resolve: {
    conditions: ['browser', 'development']
  }
})
