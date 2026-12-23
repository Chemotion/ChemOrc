import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { createOperationWatch } from "./operation-watch.svelte.js";

describe("the watch of the running operation", () => {
  let current; // the answer of GET /api/operations/current
  let finished;
  let jobs;
  let w;

  beforeEach(() => {
    vi.useFakeTimers();
    current = { active: false };
    finished = vi.fn(async () => {});
    jobs = [];
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify(current), { status: 200 })));
    w = createOperationWatch({ backendUrl: "", onRemoteFinished: finished, onBackgroundJob: (...job) => jobs.push(job) });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("holds the page until the last own request has ended", () => {
    const first = w.begin();
    const second = w.begin();
    first();
    expect(w.own).toBe(true);
    second();
    expect(w.running).toBe(false);
  });

  it("follows another session's operation to its end, then has the page read again", async () => {
    current = { active: true, operation: "upgrade", title: "Upgrading lab" };
    await w.watch();
    expect(w.remote).toBe("Upgrading lab");
    expect(finished).not.toHaveBeenCalled();
    current = { active: false };
    await vi.advanceTimersByTimeAsync(3000);
    expect(w.running).toBe(false);
    expect(finished).toHaveBeenCalledTimes(1);
    expect(vi.getTimerCount()).toBe(0);
  });

  it("does not take a request of this page for another session's operation", async () => {
    current = { active: true, operation: "stop" };
    const end = w.begin();
    await w.watch();
    expect(w.remote).toBe("");
    expect(vi.getTimerCount()).toBe(0);
    end();
  });

  it("hands over a background job once and does not block for it, but for what follows it", async () => {
    current = { active: true, operation: "setup lab" };
    await w.watch();
    await vi.advanceTimersByTimeAsync(6000);
    expect(jobs).toEqual([["setup", "lab"]]);
    expect(w.running).toBe(false);
    current = { active: true, operation: "backup" };
    await vi.advanceTimersByTimeAsync(3000);
    expect(w.remote).toBe("backup");
  });

  it("wakes only when it does not watch already", async () => {
    current = { active: true, operation: "backup" };
    await w.watch();
    w.wake();
    expect(fetch).toHaveBeenCalledTimes(1);
    w.reset(); // the session ended
    expect(w.remote).toBe("");
    w.wake();
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it("asks nothing more once the page is left, also with an answer on its way", async () => {
    current = { active: true, operation: "backup" };
    const asked = w.watch();
    w.stop();
    await asked;
    await vi.advanceTimersByTimeAsync(10000);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(w.remote).toBe("");
  });

  it("drops the answer to a question asked before the session ended", async () => {
    let answer;
    vi.stubGlobal("fetch", vi.fn(() => new Promise((resolve) => (answer = resolve))));
    const asked = w.watch();
    w.reset();
    answer(new Response(JSON.stringify({ active: true, operation: "backup" }), { status: 200 }));
    await asked;
    expect(w.remote).toBe("");
    expect(vi.getTimerCount()).toBe(0);
  });
});
