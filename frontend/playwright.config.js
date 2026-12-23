import { defineConfig } from "@playwright/test";

// Real-browser smoke/reactivity coverage, complementing vitest's jsdom suite.
// The backend is mocked via page.route() in each spec (same shapes as the
// vitest fetch mocks) rather than run for real — this exists specifically to
// catch Svelte reactivity bugs (effects/deriveds silently not firing) that
// jsdom-based tests can mask, not to be a full integration test against a
// real chemOrc server.
// PLAYWRIGHT_PORT lets several checkouts run the suite at the same time,
// each on its own preview port.
const port = Number(process.env.PLAYWRIGHT_PORT) || 4173;

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  reporter: "list",
  use: {
    baseURL: `http://127.0.0.1:${port}`
  },
  webServer: {
    command: `npm run preview -- --port ${port} --strictPort`,
    url: `http://127.0.0.1:${port}`,
    reuseExistingServer: false,
    timeout: 30_000
  }
});
