import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createInstanceSetup } from "./instance-setup.svelte.js";

const answer = (data, ok = true, status = 200) => new Response(JSON.stringify(data), { status: ok ? status : 400, headers: { "Content-Type": "application/json" } });

describe("following the setup of a created instance", () => {
  const realFetch = globalThis.fetch;
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    globalThis.fetch = realFetch;
  });

  function server(states) {
    const calls = [];
    globalThis.fetch = vi.fn(async (url, init) => {
      calls.push({ url, method: init?.method || "GET", body: init?.body });
      if (url.includes("/operations/current")) return answer({ active: true, title: "Downloading", step: "Pulling eln", done: 1, total: 3, lines: [] });
      if (init?.method === "POST") return answer({ state: "waiting" }, true, 202);
      return answer(states.length > 1 ? states.shift() : states[0]);
    });
    return calls;
  }

  it("asks while it runs, follows the operation, and says when it is over", async () => {
    server([{ state: "downloading", start: true }, { state: "downloading", start: true }, { state: "none" }]);
    const finished = [];
    const s = createInstanceSetup({ onFinished: (n, st) => finished.push([n, st]) });
    await s.watch("new-one");
    expect(s.active).toBe(true);
    await vi.advanceTimersByTimeAsync(500);
    expect(s.progress).toMatchObject({ step: "Pulling eln", done: 1, total: 3 });
    await vi.advanceTimersByTimeAsync(2000);
    await vi.advanceTimersByTimeAsync(2000);
    expect(s.state).toBe("none");
    expect(finished).toEqual([["new-one", "none"]]);
    const asked = globalThis.fetch.mock.calls.length;
    await vi.advanceTimersByTimeAsync(10000);
    expect(globalThis.fetch.mock.calls.length).toBe(asked); // nothing more to follow
    s.stop();
  });

  it("says that an admin account still waits, also when nothing is downloaded any more", async () => {
    server([{ state: "none", admin: "pending" }]);
    const waiting = [];
    const s = createInstanceSetup({ onAdminPending: (n) => waiting.push(n) });
    await s.watch("new-one");
    expect(waiting).toEqual(["new-one"]);
    s.stop();
  });

  it("keeps a failure, with its error, until Retry runs it again", async () => {
    const calls = server([{ state: "failed", error: "no space left", start: false }]);
    const s = createInstanceSetup({});
    await s.watch("new-one");
    expect(s.state).toBe("failed");
    expect(s.error).toBe("no space left");
    await s.retry();
    const post = calls.find((c) => c.method === "POST");
    expect(post.url).toBe("/api/instances/new-one/setup");
    expect(JSON.parse(post.body)).toEqual({ start: false });
    expect(s.state).toBe("waiting");
    s.stop();
  });

  it("goes on with the instance being set up when another is selected", async () => {
    server([{ state: "downloading", start: true }]);
    const s = createInstanceSetup({});
    await s.watch("new-one");
    await s.watch("other");
    expect(s.name).toBe("new-one");
    s.stop();
  });

  it("keeps what the download shows and a cancel that was asked for from one poll to the next", async () => {
    globalThis.fetch = vi.fn(async (url, init) => {
      if (url.includes("/operations/current/cancel-pull")) return answer({ cancelled: true });
      if (url.includes("/operations/current")) return answer({ active: true, pulling: true, title: "Downloading", step: "Pulling eln", done: 1, total: 3, lines: [] });
      return answer({ state: "downloading", start: true });
    });
    const s = createInstanceSetup({});
    await s.watch("new-one");
    await vi.advanceTimersByTimeAsync(600);
    expect(s.progress.step).toBe("Pulling eln");
    await s.progress.cancelPull();
    expect(s.progress.cancelling).toBe(true);
    await vi.advanceTimersByTimeAsync(5000); // several polls of the setup
    expect(s.progress.step).toBe("Pulling eln");
    expect(s.progress.cancelling).toBe(true);
    s.stop();
  });

  it("ends once the instance is gone", async () => {
    server([{ state: "downloading", start: true }]);
    const s = createInstanceSetup({});
    await s.watch("new-one");
    globalThis.fetch = vi.fn(async (url) => (url.includes("/setup") ? answer({ error: "no such instance" }, false) : answer({ active: false })));
    await vi.advanceTimersByTimeAsync(2000);
    expect([s.active, s.name, s.state]).toEqual([false, "", "none"]);
    const asked = globalThis.fetch.mock.calls.length;
    await vi.advanceTimersByTimeAsync(10000);
    expect(globalThis.fetch.mock.calls.length).toBe(asked);
  });

  it("follows nothing and keeps nothing after a reset", async () => {
    server([{ state: "downloading", start: true }]);
    const s = createInstanceSetup({});
    await s.watch("new-one");
    s.reset();
    expect(s.name).toBe("");
    expect(s.active).toBe(false);
    const asked = globalThis.fetch.mock.calls.length;
    await vi.advanceTimersByTimeAsync(10000);
    expect(globalThis.fetch.mock.calls.length).toBe(asked);
  });
});
