import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { createInstanceActionsController } from "./instance-actions.js";
import { ask } from "./ask.svelte.js";

vi.mock("./ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));


function streamOf(text) {
  return { ok: true, status: 200, body: new Response(text).body };
}

function setup() {
  const s = { output: [], error: "", success: "", refreshed: 0, outputSets: 0 };
  const notify = {
    setError: (v) => (s.error = v),
    setSuccess: (v) => (s.success = v),
    setLoading: () => {}
  };
  const bindings = {
    getSelectedInstance: () => "inst",
    getSelectedInstanceStatus: () => "Down",
    getCurrentPage: () => "dashboard",
    getTerminalOutput: () => s.output,
    setTerminalOutput: (v) => {
      s.outputSets++;
      s.output = v;
    },
    setShowTerminalLogs: () => {}
  };
  const callbacks = {
    fetchInstanceStatus: async () => {
      s.refreshed++;
    },
    resetUsersForInstanceSwitch: () => {},
    fetchUsers: async () => {}
  };
  const c = createInstanceActionsController({ backendUrl: "", notify, bindings, callbacks });
  return { s, c };
}

describe("instance actions stream handling", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("appends lines without replacing the array each time", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () =>
      streamOf('a\nb\nc\n{"status":"success","message":"ok"}\n'));
    await c.performAction("start");
    expect(s.output).toEqual(["a", "b", "c"]);
    // only the initial reset assigns; lines are pushed in place
    expect(s.outputSets).toBe(1);
    expect(s.success).toBe("ok");
  });

  it("does not take a non-JSON line starting with {\"status\": as the result", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () =>
      streamOf('{"status": pulling layer\n{"status":"success","message":"done"}\n'));
    await c.performAction("start");
    expect(s.output).toEqual(['{"status": pulling layer']);
    expect(s.success).toBe("done");
  });

  it("takes a JSON line with a status field, whatever its key order, as the result", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () =>
      streamOf('{"message":"nope","status":"error"}\n'));
    await c.performAction("start");
    expect(s.error).toBe("nope");
  });

  it("keeps the log open and the selection after a removal preview", async () => {
    const shown = [];
    let selection = "inst";
    let reinit = 0;
    const { s: out } = setup();
    const notify = { setError: () => {}, setSuccess: (v) => (out.success = v), setLoading: () => {} };
    const bindings = {
      getSelectedInstance: () => "inst",
      setSelectedInstance: (v) => (selection = v),
      getTerminalOutput: () => [],
      setTerminalOutput: () => {},
      setShowTerminalLogs: (v) => shown.push(v),
      setShowRemoveInstanceConfirmModal: () => {},
      getRemoveForce: () => false,
      getDestructiveDryRun: () => true
    };
    const c = createInstanceActionsController({ backendUrl: "", notify, bindings, callbacks: { initDashboard: async () => reinit++ } });
    vi.stubGlobal("fetch", async () => streamOf('would remove\n{"status":"success","message":"preview done"}\n'));
    await c.removeInstance();
    expect(shown).toEqual([true]);
    expect(selection).toBe("inst");
    expect(reinit).toBe(0);
  });

  it("reports a stream that ends without a result as an error and refreshes", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () => streamOf("pulling\nstill pulling\n"));
    await c.performAction("start");
    expect(s.error).toMatch(/ended without a result/);
    expect(s.error).toMatch(/check the log/);
    expect(s.refreshed).toBe(1);
  });

  it("leaves the 409 busy message to the fetch wrapper", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () => ({
      ok: false,
      status: 409,
      text: async () => JSON.stringify({ status: "busy", error: "busy", operation: "upgrade" })
    }));
    await c.performAction("start");
    expect(s.error).toBe("");
  });

  it("shows a 409 that is not the busy answer", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () => ({
      ok: false,
      status: 409,
      text: async () => JSON.stringify({ error: "the instance is being removed" })
    }));
    await c.performAction("start");
    expect(s.error).toBe("the instance is being removed");
  });

  it("still shows other HTTP errors", async () => {
    const { s, c } = setup();
    vi.stubGlobal("fetch", async () => ({
      ok: false,
      status: 500,
      text: async () => JSON.stringify({ error: "boom" })
    }));
    await c.performAction("start");
    expect(s.error).toBe("boom");
  });

  // A retired instance (one a restore replaced) is turned on only
  // after the user confirms the backend's reason; the retry forces it.
  it("asks before turning on a retired instance, then forces it", async () => {
    const { s, c } = setup();
    const urls = [];
    ask.mockResolvedValue(true);
    vi.stubGlobal("fetch", async (url) => {
      urls.push(url);
      if (urls.length === 1) {
        return { ok: false, status: 409, text: async () => JSON.stringify({ error: "inst is retired.", retired: true }) };
      }
      return streamOf('{"status":"success","message":"started"}\n');
    });
    await c.performAction("start");
    expect(urls).toEqual(["/api/instances/inst/start", "/api/instances/inst/start?forceRetired=true"]);
    expect(s.success).toBe("started");
  });

  it("leaves a retired instance off when the user declines", async () => {
    const { s, c } = setup();
    const urls = [];
    ask.mockResolvedValue(false);
    vi.stubGlobal("fetch", async (url) => {
      urls.push(url);
      return { ok: false, status: 409, text: async () => JSON.stringify({ error: "inst is retired.", retired: true }) };
    });
    await c.performAction("start");
    expect(urls).toHaveLength(1);
    expect(s.error).toBe("");
  });
});

describe("a database-only snapshot", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("reads the list of snapshots again when the Backups page shows it", async () => {
    const refreshBackupsList = vi.fn(async () => {});
    const c = createInstanceActionsController({
      backendUrl: "",
      notify: { setError() {}, setSuccess() {}, setLoading() {} },
      bindings: { getSelectedInstance: () => "inst", getCurrentPage: () => "backups" },
      callbacks: { refreshBackupsList }
    });
    vi.stubGlobal("fetch", async () => new Response(JSON.stringify({ message: "taken" }), { status: 200 }));
    await c.triggerPortionBackup("db");
    expect(refreshBackupsList).toHaveBeenCalledTimes(1);
  });
});
