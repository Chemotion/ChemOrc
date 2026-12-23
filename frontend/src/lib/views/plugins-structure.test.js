import "@testing-library/jest-dom";
import { render, screen, within } from "@testing-library/svelte";
import { describe, it, expect, afterEach, vi } from "vitest";
import PluginsView from "./PluginsView.svelte";
import { createSettingsState } from "../state/system-settings.svelte.js";

const reply = (data) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(data), text: () => Promise.resolve(JSON.stringify(data)) });
const notify = { setLoading() {}, setError() {}, setSuccess() {} };

// The Plugins page has two sections, the reverse proxy (with the sign-in) and
// the dashboards, each made of sub-sections.
describe("the structure of the Plugins page", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  async function show({ type }) {
    globalThis.fetch = vi.fn((url) => {
      if (url.endsWith("/api/system/proxy/status")) return reply({ status: "Running", type, dashboardPath: type === "traefik" ? "/traefik/" : "", configured: { proxyType: type, httpPort: 80, httpsPort: 443, sslType: "none" } });
      return reply({ status: "Not Configured" });
    });
    const settings = createSettingsState({ backendUrl: "", notify });
    render(PluginsView, { settings });
    await settings.fetchProxyStatus();
  }

  const headings = () => screen.getAllByRole("heading").map((h) => `${h.tagName.toLowerCase()} ${h.textContent.replace(/\s*Plugin\s*$/, "").trim()}`);

  it("nests the sign-in under the reverse proxy and the tools under Dashboards", async () => {
    await show({ type: "traefik" });
    expect(headings()).toEqual([
      "h2 Plugins",
      "h3 Reverse Proxy Settings",
      "h4 Sign-in",
      "h3 Dashboards",
      "h4 System Dashboard (Glances)",
      "h4 Log Viewer (Dozzle)",
      "h4 Network Dashboard (GoAccess)",
      "h4 Traefik"
    ]);
    const proxy = within(screen.getByRole("region", { name: /Reverse Proxy Settings/ }));
    expect(proxy.getByRole("region", { name: "Sign-in" })).toBeInTheDocument();
    const dashboards = within(screen.getByRole("region", { name: "Dashboards" }));
    expect(within(dashboards.getByRole("region", { name: "Traefik" })).getByRole("link", { name: "Open Traefik Dashboard" })).toHaveAttribute("href", "/traefik/");
    expect(proxy.queryByRole("link", { name: "Open Traefik Dashboard" })).not.toBeInTheDocument();
  });

  it("has no Traefik sub-section with another proxy", async () => {
    await show({ type: "nginx" });
    expect(screen.queryByRole("heading", { name: "Traefik" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Open Traefik Dashboard" })).not.toBeInTheDocument();
  });
});
