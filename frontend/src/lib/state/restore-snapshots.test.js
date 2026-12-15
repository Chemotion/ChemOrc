import { describe, it, expect, vi, afterEach } from "vitest";
import { createInstanceActionsController } from "./instance-actions.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));

function setup(selected = () => "inst") {
  const b = { list: "unset", snap: "unset", err: "unset" };
  const bindings = {
    getSelectedInstance: selected,
    setRollbackSnapshots: (v) => (b.list = v),
    setRollbackSnapshot: (v) => (b.snap = v),
    setRollbackSnapshotsError: (v) => (b.err = v)
  };
  const notify = { setError() {}, setSuccess() {}, setLoading() {} };
  return { b, c: createInstanceActionsController({ backendUrl: "", notify, bindings, callbacks: {} }) };
}

describe("loadRestoreSnapshots", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("is null while loading, then the list with the newest chosen", async () => {
    let resolve;
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    const { b, c } = setup();
    const p = c.loadRestoreSnapshots();
    expect(b.list).toBeNull();
    resolve(new Response(JSON.stringify([{ timestampStr: "s1" }, { timestampStr: "s2" }]), { status: 200 }));
    await p;
    expect(b.snap).toBe("s1");
    expect(b.err).toBe("");
  });

  it("an empty list is an empty list", async () => {
    globalThis.fetch = vi.fn(() => json([]));
    const { b, c } = setup();
    await c.loadRestoreSnapshots();
    expect(b.list).toEqual([]);
    expect(b.err).toBe("");
  });

  it("a failure is an error, never an empty list", async () => {
    globalThis.fetch = vi.fn(() => json({ error: "docker down" }, 500));
    const { b, c } = setup();
    await c.loadRestoreSnapshots();
    expect(b.list).toBeNull();
    expect(b.err).toBe("docker down");
  });

  it("drops the answer when another instance is selected meanwhile", async () => {
    let resolve;
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    let current = "a";
    const { b, c } = setup(() => current);
    const p = c.loadRestoreSnapshots();
    current = "b";
    resolve(new Response(JSON.stringify([{ timestampStr: "old" }]), { status: 200 }));
    await p;
    expect(b.list).toBeNull();
  });
});
