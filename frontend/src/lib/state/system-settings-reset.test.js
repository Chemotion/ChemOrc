import { afterEach, describe, expect, it, vi } from "vitest";
import { createSettingsState } from "./system-settings.svelte.js";

const notify = { setLoading() {}, setError() {}, setSuccess() {} };

describe("the settings after the session ended", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("keeps nothing that was read or typed", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({
      status: "Running", type: "traefik", sslEmail: "admin@example.org", path: "/tools/x/", port: 8080, enabled: true
    }))));
    const settings = createSettingsState({ notify });
    const readable = Object.keys(settings).filter((k) => typeof settings[k] !== "function");
    const plain = () => JSON.stringify(Object.fromEntries(readable.map((k) => [k, settings[k]])));
    const before = plain();
    await settings.fetchProxyStatus();
    await settings.fetchTelemetry();
    await settings.fetchTools();
    settings.proxySSLEmail = "typed@example.org";
    expect(plain()).not.toBe(before);
    settings.reset();
    expect(settings.proxySSLEmail).toBe("");
    expect(plain()).not.toContain("example.org");
    expect([settings.proxyStatus, settings.telemetry, settings.dozzle.status, settings.dozzle.url]).toEqual(["Unknown", null, "Unknown", ""]);
  });
});
