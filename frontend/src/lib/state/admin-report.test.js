import { describe, it, expect, vi, afterEach } from "vitest";
import { adminReport, watchAdmin } from "./admin-report.js";
import { createInstanceActionsController } from "./instance-actions.js";

describe("the admin account given with a new instance", () => {
  it("waits for the first start when the images are there", () => {
    const r = adminReport("lab", "setup", true, { state: "pending", error: "" });
    expect(r.note).toMatch(/after the first Start/);
    expect(r.settled).toBe(false);
  });

  it("is announced once set up after the start", () => {
    const r = adminReport("lab", "start", true, { state: "done", error: "" });
    expect(r.success).toMatch(/admin account of lab is set up/);
    expect(r.settled).toBe(true);
  });

  it("is an error that points to the Users page when it failed", () => {
    const r = adminReport("lab", "start", true, { state: "failed", error: "Email has already been taken" });
    expect(r.error).toMatch(/already been taken.*Users page/);
  });

  it("says the details are gone when the server no longer knows them, never that it is secured", () => {
    for (const phase of ["setup", "start"]) {
      const r = adminReport("lab", phase, true, { state: "", error: "" });
      expect(r.error).toMatch(/restarted.*memory only.*Users page/);
      expect(r.success).toBeUndefined();
    }
  });

  it("says nothing when none was given", () => {
    expect(adminReport("lab", "setup", false, { state: "", error: "" })).toEqual({ settled: true });
  });
});

describe("following the admin account after a start", () => {
  it("asks until it is no longer pending", async () => {
    const answers = [{ admin: "pending" }, null, { admin: "pending" }, { admin: "done" }];
    const read = vi.fn(async () => {
      const a = answers.shift();
      if (a === null) throw new Error("offline");
      return a;
    });
    expect(await watchAdmin(read, { wait: async () => {} })).toEqual({ state: "done", error: "" });
    expect(read).toHaveBeenCalledTimes(4);
  });

  it("gives up after its tries, still pending", async () => {
    const read = vi.fn(async () => ({ admin: "pending" }));
    expect(await watchAdmin(read, { tries: 3, wait: async () => {} })).toEqual({ state: "pending", error: "" });
    expect(read).toHaveBeenCalledTimes(3);
  });
});

describe("a start from the page", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("tells what follows it once it has succeeded, without waiting for it", async () => {
    const started = [];
    const notify = { setError: () => {}, setSuccess: () => {}, setLoading: () => {} };
    const bindings = {
      getSelectedInstance: () => "lab",
      setTerminalOutput: () => {},
      getTerminalOutput: () => [],
      setShowTerminalLogs: () => {},
      getSelectedInstanceStatus: () => "Up",
      getCurrentPage: () => "instance"
    };
    const callbacks = { fetchInstanceStatus: async () => {}, fetchUsers: async () => {}, resetUsersForInstanceSwitch: () => {}, afterStart: (n) => started.push(n) };
    const c = createInstanceActionsController({ backendUrl: "", notify, bindings, callbacks });
    const body = new TextEncoder().encode(JSON.stringify({ status: "success", message: "ok" }) + "\n");
    vi.stubGlobal("fetch", async () => ({ ok: true, status: 200, body: new ReadableStream({ start: (ctl) => { ctl.enqueue(body); ctl.close(); } }) }));
    await c.performAction("start");
    expect(started).toEqual(["lab"]);
    await c.performAction("stop");
    expect(started).toEqual(["lab"]);
  });
});

describe("the create request with an admin account", () => {
  afterEach(() => vi.unstubAllGlobals());

  function setup(admin) {
    const s = { sent: null, asked: [], taken: 0 };
    let held = admin;
    const notify = { setError: () => {}, setSuccess: () => {}, setLoading: () => {} };
    const bindings = {
      getNewInstanceForm: () => ({ name: "lab", address: "", port: "", use: "embedded" }),
      takeNewInstanceAdmin: () => {
        s.taken++;
        const a = held;
        held = null;
        return a;
      },
      noteAdminAsked: (name) => s.asked.push(name),
      resetNewInstanceForm: () => {},
      setShowNewInstanceModal: () => {}
    };
    const callbacks = { initDashboard: async () => {}, refreshInstances: async () => {} };
    return { s, c: createInstanceActionsController({ backendUrl: "", notify, bindings, callbacks }) };
  }

  it("sends it once, and notes the instance it was asked for", async () => {
    const admin = { email: "boss@example.org", firstname: "Ada", lastname: "Boss", password: "pw" };
    const { s, c } = setup(admin);
    vi.stubGlobal("fetch", async (_url, init) => {
      s.sent = JSON.parse(init.body);
      return { ok: true, status: 200, text: async () => JSON.stringify({ name: "lab" }), json: async () => ({ name: "lab" }) };
    });
    await c.createInstance();
    expect(s.sent.admin).toEqual(admin);
    expect(s.asked).toEqual(["lab"]);
  });

  it("sends no admin field when none was given", async () => {
    const { s, c } = setup(null);
    vi.stubGlobal("fetch", async (_url, init) => {
      s.sent = JSON.parse(init.body);
      return { ok: true, status: 200, text: async () => JSON.stringify({ name: "lab" }), json: async () => ({ name: "lab" }) };
    });
    await c.createInstance();
    expect("admin" in s.sent).toBe(false);
    expect(s.asked).toEqual([]);
  });
});
