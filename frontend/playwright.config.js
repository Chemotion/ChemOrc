import { defineConfig } from "@playwright/test";

// Real-browser smoke/reactivity coverage, complementing vitest's jsdom suite.
// The backend is mocked via page.route() in each spec (same shapes as the
// vitest fetch mocks) rather than run for real — this exists specifically to
// catch Svelte reactivity bugs (effects/deriveds silently not firing) that
// jsdom-based tests can mask, not to be a full integration test against a
// real chemOrc server.
export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  reporter: "list",
  use: {
    baseURL: "http://127.0.0.1:4173"
  },
  webServer: {
    command: "npm run preview -- --port 4173 --strictPort",
    url: "http://127.0.0.1:4173",
    reuseExistingServer: false,
    timeout: 30_000
  }
});
