import "@testing-library/jest-dom";
import { render, screen, waitFor, within } from "@testing-library/svelte";
import { describe, it, expect, afterEach, vi } from "vitest";
import PluginsView from "./PluginsView.svelte";
import { createSettingsState } from "../state/system-settings.svelte.js";

const reply = (data) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(data), text: () => Promise.resolve(JSON.stringify(data)) });
const notify = { setLoading() {}, setError() {}, setSuccess() {} };

// The Network Dashboard reads the reverse proxy's log: its card stays on the
// Plugins page, but can't be set up or started without a proxy, and says why.
describe("the Network Dashboard on the Plugins page", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  async function show({ proxy, goaccess }) {
    globalThis.fetch = vi.fn((url) => {
      if (url.endsWith("/api/system/proxy/status")) return reply({ status: proxy ? "Running" : "Not Configured", configured: proxy ? { proxyType: "nginx", httpPort: 80, httpsPort: 443, sslType: "letsencrypt" } : null });
      if (url.endsWith("/api/system/goaccess/status")) return reply({ status: goaccess, port: 24368, anonymize: true });
      return reply({ status: "Not Configured" });
    });
    const settings = createSettingsState({ backendUrl: "", notify });
    render(PluginsView, { settings });
    await settings.fetchProxyStatus?.();
    await settings.goaccess.fetchStatus();
    return within(screen.getByTestId("plugin-goaccess"));
  }

  it("without a proxy: shown, its buttons disabled, with the reason", async () => {
    const card = await show({ proxy: false, goaccess: "Not Configured" });
    expect(card.getByText(/needs a reverse proxy/)).toBeInTheDocument();
    expect(card.getByRole("button", { name: "Save Configuration" })).toBeDisabled();
    expect(card.getByRole("button", { name: /Start Network Dashboard/ })).toBeDisabled();
  });

  it("with a proxy: nothing blocks it", async () => {
    const card = await show({ proxy: true, goaccess: "Not Configured" });
    await waitFor(() => expect(card.getByRole("button", { name: "Save Configuration" })).toBeEnabled());
    expect(card.queryByText(/needs a reverse proxy/)).toBeNull();
  });

  it("already set up: it can still be stopped when the proxy is gone", async () => {
    const card = await show({ proxy: false, goaccess: "Running" });
    expect(card.queryByText(/needs a reverse proxy/)).toBeNull();
    expect(card.getByRole("button", { name: /Stop Network Dashboard/ })).toBeEnabled();
  });
});
