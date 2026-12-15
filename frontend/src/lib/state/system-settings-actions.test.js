import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { createSettingsState } from "./system-settings.svelte.js";
import { ask } from "./ask.svelte.js";

vi.mock("./ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));


// the streamed answer of a removal: lines of work, then the status line
const stream = (...lines) => Promise.resolve(new Response(lines.join("\n") + "\n", { status: 200 }));

describe("settings actions", () => {
  const orig = globalThis.fetch;
  let notes, changed, settings;
  beforeEach(() => {
    notes = { error: [], success: [] };
    changed = 0;
    settings = createSettingsState({
      backendUrl: "",
      notify: { setLoading() {}, setError: (m) => m && notes.error.push(m), setSuccess: (m) => m && notes.success.push(m) },
      onInstancesChanged: async () => {
        changed++;
      }
    });
    ask.mockClear();
  });
  afterEach(() => {
    globalThis.fetch = orig;
  });

  it("the proxy form follows the server when its proxy type changed, and keeps typed values otherwise", async () => {
    const status = (proxyType, httpPort) => Promise.resolve(new Response(JSON.stringify({
      status: "Running", configured: { proxyType, httpPort, sslType: "none" }
    }), { status: 200 }));
    globalThis.fetch = vi.fn(() => status("nginx", 80));
    await settings.fetchProxyStatus();
    expect(settings.proxyType).toBe("nginx");
    settings.proxyHttpPort = 8080; // typed, not saved
    await settings.fetchProxyStatus();
    expect(settings.proxyHttpPort).toBe(8080);
    globalThis.fetch = vi.fn(() => status("apache", 80));
    await settings.fetchProxyStatus();
    expect(settings.proxyType).toBe("apache");
    expect(settings.proxyHttpPort).toBe(80);
  });

  it("removing a retired instance reports a failed removal", async () => {
    globalThis.fetch = vi.fn((url, o) =>
      o && o.method === "DELETE" ? stream("Removing...", JSON.stringify({ status: "error", message: "the volume is busy" })) : stream("[]")
    );
    await settings.removeRetiredInstance("retired-a-2026-12-01");
    expect(notes.error).toEqual(["the volume is busy"]);
    expect(notes.success).toEqual([]);
    expect(changed).toBe(0);
  });

  it("removing a retired instance says so only when the stream ends with success, and reads the instances again", async () => {
    globalThis.fetch = vi.fn((url, o) =>
      o && o.method === "DELETE" ? stream("Removing...", JSON.stringify({ status: "success", message: "done" })) : stream("[]")
    );
    await settings.removeRetiredInstance("retired-a-2026-12-01");
    expect(notes.success).toEqual(["Removed the retired instance retired-a-2026-12-01."]);
    expect(changed).toBe(1);
  });

  it("a removal stream that ends without a status line is a failure", async () => {
    globalThis.fetch = vi.fn((url, o) => (o && o.method === "DELETE" ? stream("Removing...") : stream("[]")));
    await settings.removeRetiredInstance("retired-a-2026-12-01");
    expect(notes.error[0]).toMatch(/ended without a result/);
    expect(notes.success).toEqual([]);
  });
});
