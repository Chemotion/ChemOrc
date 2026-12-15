import { describe, it, expect, afterEach, vi } from "vitest";
import { createInstanceActionsController } from "./instance-actions.js";

const streamOf = (text) => ({ ok: true, status: 200, body: new Response(text).body });

function setup() {
  const s = { error: "", refreshed: 0, initialised: 0 };
  const notify = { setError: (v) => (s.error = v), setSuccess: () => {}, setLoading: () => {} };
  const bindings = {
    getNewInstanceForm: () => ({ name: "try-orch", address: "", port: "", use: "embedded" }),
    resetNewInstanceForm: () => {},
    setShowNewInstanceModal: () => {},
    setTerminalOutput: () => {},
    getTerminalOutput: () => [],
    setShowTerminalLogs: () => {}
  };
  const callbacks = {
    initDashboard: async () => {
      s.initialised++;
    },
    refreshInstances: async () => {
      s.refreshed++;
    }
  };
  return { s, c: createInstanceActionsController({ backendUrl: "", notify, bindings, callbacks }) };
}

describe("a failed instance creation", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("reads the instance list again and keeps the error, so no name that isn't there is offered", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () => streamOf('pulling\n{"status":"error","message":"docker compose up failed"}\n'));
    await c.createInstance();
    expect(s.error).toBe("docker compose up failed");
    expect(s.refreshed).toBe(1);
    expect(s.initialised).toBe(0);
  });

  it("does not need that refresh when the creation succeeded (the dashboard is initialised)", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () => streamOf('{"status":"success","message":"made"}\n'));
    await c.createInstance();
    expect(s.initialised).toBe(1);
    expect(s.refreshed).toBe(0);
  });
});
