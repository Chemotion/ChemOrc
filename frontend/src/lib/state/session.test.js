import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { createSessionController } from "./session.js";

describe("createSessionController", () => {
  let token;
  let connectionState;
  let controller;

  beforeEach(() => {
    vi.useFakeTimers();
    token = "";
    connectionState = "connected";
    controller = createSessionController({
      backendUrl: "",
      onTokenChange: (v) => (token = v),
      onConnectionStateChange: (v) => (connectionState = v),
      getConnectionState: () => connectionState
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("exchanges a valid token, sets connected, and returns true", async () => {
    const fetchSpy = (globalThis.fetch = vi.fn(() => Promise.resolve(new Response('{"session":"5e55104"}', { status: 200 }))));
    const ok = await controller.exchangeToken("acid-zoom-crane-jolt");
    expect(ok).toBe(true);
    // the server's CSRF guard refuses an exchange without it
    const headers = fetchSpy.mock.calls[0][1].headers;
    expect(headers.get("X-Requested-With")).toBe("chemOrc");
    expect(headers.get("Content-Type")).toBe("application/json");
    // the page keeps the session id, not the token
    expect(token).toBe("5e55104");
    expect(connectionState).toBe("connected");
  });

  it("returns false and does not set a token on an invalid token", async () => {
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response("{}", { status: 401 })));
    const ok = await controller.exchangeToken("wrong-words-here-now");
    expect(ok).toBe(false);
    expect(token).toBe("");
  });

  it("does not take an answer it cannot read for a session", async () => {
    connectionState = "reconnecting";
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response("<html>bad gateway</html>", { status: 200 })));
    expect(await controller.exchangeToken("acid-zoom-crane-jolt")).toBe(false);
    expect(token).toBe("");
    expect(connectionState).toBe("reconnecting");
  });

  it("says the answer could not be read when the token was accepted but the body is no JSON", async () => {
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response("<html>proxy page</html>", { status: 200 })));
    expect(await controller.exchangeToken("acid-zoom-crane-jolt")).toBe(false);
    expect(controller.exchangeError()).toMatch(/could not be read/);
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response("{}", { status: 401 })));
    await controller.exchangeToken("wrong-words-here-now");
    expect(controller.exchangeError()).toBe("");
  });

  it("reports a rate-limit answer as its status", async () => {
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response("{}", { status: 429 })));
    expect(await controller.exchangeToken("acid-zoom-crane-jolt")).toBe(false);
    expect(controller.exchangeStatus()).toBe(429);
  });

  it("moves to reconnecting on a network-level failure, back to connected on the next success", () => {
    controller.markUnreachable();
    expect(connectionState).toBe("reconnecting");

    controller.markReachable();
    expect(connectionState).toBe("connected");
  });

  it("logs off immediately on 401, without waiting for the unreachable timeout", () => {
    controller.handleUnauthorized();
    expect(connectionState).toBe("logged-out");
    expect(token).toBe("");
  });

  it("stays in reconnecting through repeated failures under 5 minutes, then logs off past it", () => {
    const start = Date.now();
    vi.setSystemTime(start);

    controller.markUnreachable();
    expect(connectionState).toBe("reconnecting");

    vi.setSystemTime(start + 4 * 60 * 1000);
    controller.markUnreachable();
    expect(connectionState).toBe("reconnecting");

    vi.setSystemTime(start + 5 * 60 * 1000 + 1);
    controller.markUnreachable();
    expect(connectionState).toBe("logged-out");
    expect(token).toBe("");
  });

  it("a reachable response before the 5-minute mark resets the unreachable clock", () => {
    const start = Date.now();
    vi.setSystemTime(start);
    controller.markUnreachable();

    vi.setSystemTime(start + 4 * 60 * 1000);
    controller.markReachable();
    expect(connectionState).toBe("connected");

    // Without the reset, this absolute time would already be past the
    // original 5-minute mark; since reachability intervened, the clock
    // should have restarted from scratch.
    vi.setSystemTime(start + 4 * 60 * 1000 + 4 * 60 * 1000);
    controller.markUnreachable();
    expect(connectionState).toBe("reconnecting");
  });

  it("does not re-trigger once already logged out", () => {
    controller.handleUnauthorized();
    expect(connectionState).toBe("logged-out");

    controller.markUnreachable();
    expect(connectionState).toBe("logged-out");
  });

  it("logout calls /api/shutdown with a Bearer token and clears local session state", async () => {
    const fetchSpy = (globalThis.fetch = vi.fn(() => Promise.resolve(new Response("{}", { status: 200 }))));
    token = "acid-zoom-crane-jolt";

    await controller.logout(token);

    expect(fetchSpy).toHaveBeenCalledWith("/api/shutdown", expect.objectContaining({ method: "POST" }));
    const headers = fetchSpy.mock.calls[0][1].headers;
    expect(headers.get("Authorization")).toBe("Bearer acid-zoom-crane-jolt");
    expect(headers.get("X-Requested-With")).toBe("chemOrc");
    expect(token).toBe("");
    expect(connectionState).toBe("logged-out");
  });

  it("logout still clears local state even if the shutdown request itself fails to complete", async () => {
    globalThis.fetch = vi.fn(() => Promise.reject(new TypeError("network error")));
    await controller.logout("some-token-here-now");
    expect(token).toBe("");
    expect(connectionState).toBe("logged-out");
  });
});
