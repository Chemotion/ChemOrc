import { describe, it, expect, afterEach, vi } from "vitest";
import { createInstanceActionsController } from "./instance-actions.js";

const answer = (status, body) => ({ ok: status < 400, status, text: async () => JSON.stringify(body), json: async () => body });

function setup(form = {}) {
  const s = { error: "", success: "", refreshed: 0, initialised: 0, watched: [], sent: null, closed: false };
  const notify = { setError: (v) => (s.error = v), setSuccess: (v) => (s.success = v), setLoading: () => {} };
  const bindings = {
    getNewInstanceForm: () => ({ name: "try-orch", address: "", port: "", use: "embedded", ...form }),
    resetNewInstanceForm: () => {},
    setShowNewInstanceModal: (v) => (s.closed = !v)
  };
  const callbacks = {
    initDashboard: async () => {
      s.initialised++;
    },
    refreshInstances: async () => {
      s.refreshed++;
    },
    watchSetup: async (name) => s.watched.push(name)
  };
  return { s, c: createInstanceActionsController({ backendUrl: "", notify, bindings, callbacks }) };
}

describe("creating an instance", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("asks for a creation in the background, with the extra options", async () => {
    const { s, c } = setup({ port: "4123", skipServices: ["spectra"] });
    vi.stubGlobal("fetch", async (_url, init) => {
      s.sent = JSON.parse(init.body);
      return answer(200, { message: "made", name: "try-orch", state: "waiting" });
    });
    await c.createInstance();
    expect(s.sent).toMatchObject({ name: "try-orch", port: 4123, skipServices: ["spectra"], background: true });
  });

  it("asks for no start, with every service: the user starts the instance", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async (_url, init) => {
      s.sent = JSON.parse(init.body);
      return answer(200, { message: "made", name: "try-orch" });
    });
    await c.createInstance();
    expect(s.sent).toMatchObject({ skipServices: [] });
    expect("start" in s.sent).toBe(false);
  });

  it("closes the form at once, follows the download and says the instance is made", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () => answer(200, { message: "made", name: "try-orch" }));
    await c.createInstance();
    expect(s.closed).toBe(true);
    expect(s.initialised).toBe(1);
    expect(s.success).toBe("made");
    expect(s.watched).toEqual(["try-orch"]);
  });

  it("reads the instance list again and keeps the error when it failed", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () => answer(500, { error: "port 4000 is taken" }));
    await c.createInstance();
    expect(s.error).toBe("port 4000 is taken");
    expect(s.refreshed).toBe(1);
    expect(s.initialised).toBe(0);
    expect(s.watched).toEqual([]);
  });
});
