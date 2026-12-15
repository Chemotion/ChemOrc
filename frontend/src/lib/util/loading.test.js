import { describe, it, expect, vi, afterEach } from "vitest";
import { nextLoadingCount } from "./loading.js";
import { createInstanceActionsController } from "../state/instance-actions.js";

describe("loading tracks in-flight work", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("counts up and down and never goes below zero", () => {
    expect(nextLoadingCount(0, true)).toBe(1);
    expect(nextLoadingCount(1, true)).toBe(2);
    expect(nextLoadingCount(2, false)).toBe(1);
    expect(nextLoadingCount(0, false)).toBe(0);
  });

  it("stays on until the last of two overlapping requests ends", async () => {
    let count = 0;
    const notify = {
      setLoading: (v) => (count = nextLoadingCount(count, v)),
      setError() {},
      setSuccess() {}
    };
    const bindings = {
      getSelectedInstance: () => "inst",
      getSelectedInstanceStatus: () => "Up",
      getCurrentPage: () => "dashboard",
      getTerminalOutput: () => [],
      setTerminalOutput() {},
      getDestructiveDryRun: () => false,
      setShowResetConfirmModal() {},
      setShowTerminalLogs() {}
    };
    const callbacks = { fetchInstanceStatus: async () => {}, resetUsersForInstanceSwitch() {}, fetchUsers: async () => {} };
    const c = createInstanceActionsController({ backendUrl: "", notify, bindings, callbacks });

    // the ping is quick, the reset stays pending until released
    let release;
    const slow = new Promise((resolve) => (release = resolve));
    vi.stubGlobal("fetch", (url) =>
      url.endsWith("/ping")
        ? Promise.resolve(new Response('{"ping":"pong"}', { status: 200 }))
        : slow.then(() => new Response("", { status: 500 }))
    );

    const long = c.resetInstance();
    await c.pingInstance();
    expect(count).toBe(1); // the ping ended, the reset still runs
    release();
    await long;
    expect(count).toBe(0);
  });
});
