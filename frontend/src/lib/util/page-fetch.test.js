import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { installPageFetch } from "./page-fetch.js";
import { flushPromises } from "../../test-flush.js";

describe("the page's own fetch", () => {
  let server; // the browser's fetch below the wrapper
  let answer;
  let session;
  let operations;
  let ended;
  let errors;
  let connection;
  let restore;

  beforeEach(() => {
    answer = () => Promise.resolve(new Response("{}", { status: 200 }));
    server = vi.fn((...call) => answer(...call));
    vi.stubGlobal("fetch", server);
    session = { handleUnauthorized: vi.fn(), markReachable: vi.fn(), markUnreachable: vi.fn() };
    ended = vi.fn();
    operations = { begin: vi.fn(() => ended), wake: vi.fn() };
    errors = [];
    connection = "connected";
    restore = installPageFetch({
      backendUrl: "",
      session,
      getToken: () => "sess",
      getConnectionState: () => connection,
      operations,
      setError: (m) => errors.push(m)
    });
  });
  afterEach(() => {
    restore();
    vi.unstubAllGlobals();
  });

  const reports = () => server.mock.calls.filter(([u]) => u === "/api/system/client-log").map(([, init]) => JSON.parse(init.body));

  it("gives the session and the GUI header to chemOrc's API only", async () => {
    await window.fetch("/api/instances");
    const headers = server.mock.calls[0][1].headers;
    expect(headers.get("Authorization")).toBe("Bearer sess");
    expect(headers.get("X-Requested-With")).toBe("chemOrc");
    for (const other of ["https://example.org/api/instances", "/dozzle/api/x"]) {
      await window.fetch(other, { method: "POST" });
      expect(server.mock.lastCall[1].headers).toBeUndefined();
    }
    expect(operations.begin).not.toHaveBeenCalled();
    expect(session.markReachable).toHaveBeenCalledTimes(1);
  });

  it("counts a change as an operation until its answer is read; not a read, nor what the gate lets through", async () => {
    let close;
    answer = () => Promise.resolve(new Response(new ReadableStream({ start: (c) => (close = () => c.close()) }), { status: 200 }));
    await window.fetch("/api/instances/lab/stop", { method: "POST" });
    await flushPromises();
    expect(operations.begin).toHaveBeenCalledTimes(1);
    expect(ended).not.toHaveBeenCalled();
    close();
    await vi.waitFor(() => expect(ended).toHaveBeenCalledTimes(1));

    answer = () => Promise.resolve(new Response("{}", { status: 200 }));
    await window.fetch("/api/instances");
    await window.fetch("/api/system/cron-failures/clear", { method: "POST" });
    expect(operations.begin).toHaveBeenCalledTimes(1);
  });

  it("says the server is busy and has the running operation watched; another 409 is left to its caller", async () => {
    answer = () => Promise.resolve(new Response('{"status":"busy","operation":"backup","title":"Snapshot of lab"}', { status: 409 }));
    await window.fetch("/api/instances/lab/stop", { method: "POST" });
    await flushPromises();
    expect(errors).toEqual(["Another operation is already running (Snapshot of lab). Please wait for it to finish."]);
    expect(operations.wake).toHaveBeenCalledTimes(1);
    expect(ended).toHaveBeenCalledTimes(1);
    answer = () => Promise.resolve(new Response('{"error":"retired","retired":true}', { status: 409 }));
    await window.fetch("/api/instances/lab/start", { method: "POST" });
    await flushPromises();
    expect(errors).toHaveLength(1);
    expect(operations.wake).toHaveBeenCalledTimes(1);
  });

  it("tells the session about a refused login and an unreachable server, not about a request the page stopped", async () => {
    answer = () => Promise.resolve(new Response("{}", { status: 401 }));
    await window.fetch("/api/instances");
    expect(session.handleUnauthorized).toHaveBeenCalledTimes(1);
    answer = () => Promise.reject(new TypeError("refused"));
    await window.fetch("/api/instances").catch(() => {});
    await flushPromises();
    expect(session.markUnreachable).toHaveBeenCalledTimes(1);
    const stopped = new AbortController();
    stopped.abort();
    await window.fetch("/api/instances", { signal: stopped.signal }).catch(() => {});
    await flushPromises();
    expect(session.markUnreachable).toHaveBeenCalledTimes(1);
  });

  it("reports a failed call to the server's log, but no network failure once the connection is known to be gone", async () => {
    const fail = (make) => (answer = (u) => (u === "/api/system/client-log" ? Promise.resolve(new Response("{}")) : make()));
    fail(() => Promise.resolve(new Response("{}", { status: 500 })));
    await window.fetch("/api/instances/lab");
    await flushPromises();
    expect(reports()).toEqual([expect.objectContaining({ kind: "api", method: "GET", url: "/api/instances/lab", status: 500 })]);
    connection = "reconnecting";
    fail(() => Promise.reject(new TypeError("refused")));
    await window.fetch("/api/instances/lab").catch(() => {});
    await flushPromises();
    expect(reports()).toHaveLength(1);
  });

  it("is taken off again, unless something wrapped it since", () => {
    restore();
    expect(window.fetch).toBe(server);
    const again = installPageFetch({ backendUrl: "", session, getToken: () => "", getConnectionState: () => connection, operations, setError: () => {} });
    const other = vi.fn();
    window.fetch = other;
    again();
    expect(window.fetch).toBe(other);
  });
});
