import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { apiFetch, configureApi, getJSON, instancePath, sendJSON } from "./api.js";
import { flushPromises } from "../../test-flush.js";

afterEach(() => vi.unstubAllGlobals());

const serve = (body, status = 200) => {
  const server = vi.fn(() => Promise.resolve(new Response(body, { status })));
  vi.stubGlobal("fetch", server);
  return server;
};

describe("instancePath", () => {
  it("encodes every segment", () => {
    expect(instancePath("lab-1_a")).toBe("/api/instances/lab-1_a");
    expect(instancePath("a#b?", "users", "x+y@example.org")).toBe("/api/instances/a%23b%3F/users/x%2By%40example.org");
  });
});

describe("requests", () => {
  it("are made with what the caller gave", async () => {
    const server = serve("{}");
    await apiFetch("/api/instances");
    expect(server.mock.lastCall).toEqual(["/api/instances"]);
    await sendJSON("/api/instances", "POST", { a: 1 });
    expect(server.mock.lastCall).toEqual(["/api/instances", { method: "POST", headers: { "Content-Type": "application/json" }, body: '{"a":1}' }]);
  });
});

describe("getJSON", () => {
  it("throws the server's error with its reference", async () => {
    serve(JSON.stringify({ error: "nope", ref: "r/1" }), 500);
    await expect(getJSON("/api/x")).rejects.toThrow("nope (reference r/1)");
  });
  it("returns the parsed body", async () => {
    serve("[1]");
    expect(await getJSON("/api/x")).toEqual([1]);
  });
});

describe("a configured client", () => {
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
    restore = configureApi({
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
    await apiFetch("/api/instances");
    const headers = server.mock.calls[0][1].headers;
    expect(headers.get("Authorization")).toBe("Bearer sess");
    expect(headers.get("X-Requested-With")).toBe("chemOrc");
    for (const other of ["/dozzle/api/x", "/api/../dozzle/api/x"]) {
      await apiFetch(other, { method: "POST" });
      expect(server.mock.lastCall[1].headers).toBeUndefined();
    }
    // nor to a request made past the client
    await window.fetch("/api/instances", { method: "POST" });
    expect(server.mock.lastCall[1].headers).toBeUndefined();
    expect(operations.begin).not.toHaveBeenCalled();
    expect(session.markReachable).toHaveBeenCalledTimes(1);
  });

  it("counts a change as an operation until its answer is read; not a read, nor what the gate lets through", async () => {
    let close;
    answer = () => Promise.resolve(new Response(new ReadableStream({ start: (c) => (close = () => c.close()) }), { status: 200 }));
    await apiFetch("/api/instances/lab/stop", { method: "POST" });
    await flushPromises();
    expect(operations.begin).toHaveBeenCalledTimes(1);
    expect(ended).not.toHaveBeenCalled();
    close();
    await vi.waitFor(() => expect(ended).toHaveBeenCalledTimes(1));

    answer = () => Promise.resolve(new Response("{}", { status: 200 }));
    await apiFetch("/api/instances");
    await apiFetch("/api/system/cron-failures/clear", { method: "POST" });
    expect(operations.begin).toHaveBeenCalledTimes(1);
  });

  it("says the server is busy and has the running operation watched; another 409 is left to its caller", async () => {
    answer = () => Promise.resolve(new Response('{"status":"busy","operation":"backup","title":"Snapshot of lab"}', { status: 409 }));
    await apiFetch("/api/instances/lab/stop", { method: "POST" });
    await flushPromises();
    expect(errors).toEqual(["Another operation is already running (Snapshot of lab). Please wait for it to finish."]);
    expect(operations.wake).toHaveBeenCalledTimes(1);
    expect(ended).toHaveBeenCalledTimes(1);
    answer = () => Promise.resolve(new Response('{"error":"retired","retired":true}', { status: 409 }));
    await apiFetch("/api/instances/lab/start", { method: "POST" });
    await flushPromises();
    expect(errors).toHaveLength(1);
    expect(operations.wake).toHaveBeenCalledTimes(1);
  });

  it("tells the session about a refused login and an unreachable server, not about a request the page stopped", async () => {
    answer = () => Promise.resolve(new Response("{}", { status: 401 }));
    await apiFetch("/api/instances");
    expect(session.handleUnauthorized).toHaveBeenCalledTimes(1);
    answer = () => Promise.reject(new TypeError("refused"));
    await apiFetch("/api/instances").catch(() => {});
    await flushPromises();
    expect(session.markUnreachable).toHaveBeenCalledTimes(1);
    const stopped = new AbortController();
    stopped.abort();
    await apiFetch("/api/instances", { signal: stopped.signal }).catch(() => {});
    await flushPromises();
    expect(session.markUnreachable).toHaveBeenCalledTimes(1);
  });

  it("reports a failed call to the server's log, but no network failure once the connection is known to be gone", async () => {
    const fail = (make) => (answer = (u) => (u === "/api/system/client-log" ? Promise.resolve(new Response("{}")) : make()));
    fail(() => Promise.resolve(new Response("{}", { status: 500 })));
    await apiFetch("/api/instances/lab");
    await flushPromises();
    expect(reports()).toEqual([expect.objectContaining({ kind: "api", method: "GET", url: "/api/instances/lab", status: 500 })]);
    connection = "reconnecting";
    fail(() => Promise.reject(new TypeError("refused")));
    await apiFetch("/api/instances/lab").catch(() => {});
    await flushPromises();
    expect(reports()).toHaveLength(1);
  });

  it("sends a change as its caller wrote it, with the two headers added", async () => {
    const body = JSON.stringify({ a: 1 });
    await apiFetch("/api/instances", { method: "POST", headers: { "Content-Type": "application/json" }, body });
    const [url, init] = server.mock.calls[0];
    expect(url).toBe("/api/instances");
    expect(Object.keys(init).sort()).toEqual(["body", "headers", "method"]);
    expect(init.body).toBe(body);
    expect([...init.headers]).toEqual([["authorization", "Bearer sess"], ["content-type", "application/json"], ["x-requested-with", "chemOrc"]]);
  });

  it("leaves the login exchange out of the tracking", async () => {
    answer = () => Promise.resolve(new Response("{}", { status: 401 }));
    await apiFetch("/api/auth/exchange", { method: "POST" });
    await flushPromises();
    expect(server.mock.calls[0][1].headers.get("X-Requested-With")).toBe("chemOrc");
    expect(session.handleUnauthorized).not.toHaveBeenCalled();
    expect(operations.begin).not.toHaveBeenCalled();
    expect(reports()).toEqual([]);
  });

  it("hands a streamed answer to its caller while it is still arriving, and ends with a broken one", async () => {
    let feed;
    answer = () => Promise.resolve(new Response(new ReadableStream({ start: (c) => (feed = c) }), { status: 200 }));
    const res = await apiFetch("/api/instances/lab/stop", { method: "POST" });
    const reader = res.body.getReader();
    feed.enqueue(new TextEncoder().encode("line\n"));
    expect(new TextDecoder().decode((await reader.read()).value)).toBe("line\n");
    expect(ended).not.toHaveBeenCalled();
    feed.error(new TypeError("cut"));
    await vi.waitFor(() => expect(ended).toHaveBeenCalledTimes(1));
  });

  it("ends the operation of a change that got no answer, and passes the caller's signal on", async () => {
    answer = () => Promise.reject(new TypeError("refused"));
    const controller = new AbortController();
    await expect(apiFetch("/api/instances/lab/stop", { method: "POST", signal: controller.signal })).rejects.toThrow("refused");
    expect(server.mock.calls[0][1].signal).toBe(controller.signal);
    await flushPromises();
    expect(ended).toHaveBeenCalledTimes(1);
  });

  it("gives a downloaded file to its caller as it came", async () => {
    answer = () => Promise.resolve(new Response("a,b\n", { status: 200, headers: { "Content-Disposition": 'attachment; filename="x.csv"' } }));
    const res = await apiFetch("/api/system/credentials/download", { method: "POST" });
    expect(res.headers.get("Content-Disposition")).toBe('attachment; filename="x.csv"');
    expect(await res.text()).toBe("a,b\n");
    expect(operations.begin).not.toHaveBeenCalled();
  });

  it("sends requests as written once it is taken back, unless it was configured again", async () => {
    restore();
    await apiFetch("/api/instances");
    expect(server.mock.lastCall).toEqual(["/api/instances"]);
    const first = configureApi({ session, getToken: () => "one", getConnectionState: () => connection, operations, setError: () => {} });
    const second = configureApi({ session, getToken: () => "two", getConnectionState: () => connection, operations, setError: () => {} });
    first();
    await apiFetch("/api/instances");
    expect(server.mock.lastCall[1].headers.get("Authorization")).toBe("Bearer two");
    second();
  });
});
