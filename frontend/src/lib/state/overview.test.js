import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { createOverview, READ_EVERY } from "./overview.svelte.js";

const json = (data, status = 200) => new Response(JSON.stringify(data), { status });
const flush = () => vi.advanceTimersByTimeAsync(0);

describe("the overview of all instances", () => {
  let list, waiting, paused;
  const urls = () => fetch.mock.calls.map(([u]) => String(u));
  const lists = () => urls().filter((u) => u === "/api/system/overview").length;
  beforeEach(() => {
    vi.useFakeTimers();
    paused = false;
    waiting = [];
    list = () => json([...Array(6).keys()].map((i) => ({ name: `i${i}`, status: i === 5 ? "Exited" : "Up" })));
    vi.stubGlobal("fetch", vi.fn((url) => (String(url) === "/api/system/overview" ? Promise.resolve(list()) : new Promise((done) => waiting.push(done)))));
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });
  const answerAll = async () => {
    while (waiting.length > 0) {
      waiting.shift()(json({ up: true }));
      await flush();
    }
  };

  it("shows the list at once and reads the health of the running ones, four at a time", async () => {
    const o = createOverview();
    o.read();
    await flush();
    expect(o.instances).toHaveLength(6);
    expect(waiting).toHaveLength(4);
    expect(o.loading).toBe(true);
    waiting.shift()(json({ error: "no answer" }, 500));
    await flush();
    expect(o.health.i0).toMatchObject({ data: null, error: "no answer" });
    await answerAll();
    expect(Object.keys(o.health).sort()).toEqual(["i0", "i1", "i2", "i3", "i4"]);
    expect(o.loading).toBe(false);
    o.stop();
  });

  it("reads again each minute, not while paused, and not after it is stopped", async () => {
    const o = createOverview({ isPaused: () => paused });
    o.read();
    await flush();
    await answerAll();
    paused = true;
    await vi.advanceTimersByTimeAsync(READ_EVERY);
    expect(lists()).toBe(1);
    paused = false;
    await vi.advanceTimersByTimeAsync(READ_EVERY);
    expect(lists()).toBe(2);
    const before = urls().length;
    o.stop();
    await answerAll();
    await vi.advanceTimersByTimeAsync(3 * READ_EVERY);
    expect(urls()).toHaveLength(before);
    expect(o.loading).toBe(false);
  });

  it("asks no health of an instance that must be upgraded first", async () => {
    list = () => json([{ name: "old", status: "Up", upgradeRequired: "Upgrade it." }, { name: "new", status: "Up" }]);
    const o = createOverview();
    o.read();
    await flush();
    expect(urls().filter((u) => u.endsWith("/health"))).toEqual(["/api/instances/new/health"]);
    o.stop();
  });

  it("forgets everything at a reset, also what is still on its way", async () => {
    const o = createOverview();
    o.read();
    await flush();
    o.sortBy("users");
    waiting.shift()(json({ up: true }));
    await flush();
    o.reset();
    await answerAll();
    await vi.advanceTimersByTimeAsync(2 * READ_EVERY);
    expect([o.instances, o.health, o.readAt, o.loading, o.sort.key]).toEqual([[], {}, null, false, "name"]);
    expect(lists()).toBe(1);
  });

  it("keeps the former state when a later read fails, and tries again", async () => {
    const o = createOverview();
    o.read();
    await flush();
    await answerAll();
    list = () => json({ error: "gone" }, 500);
    await vi.advanceTimersByTimeAsync(READ_EVERY);
    expect(o.error).toBe("gone");
    expect(o.instances).toHaveLength(6);
    expect(o.health.i1.data).toEqual({ up: true });
    list = () => json([{ name: "i1", status: "Exited" }]);
    await vi.advanceTimersByTimeAsync(READ_EVERY);
    expect(o.error).toBe("");
    expect(Object.keys(o.health)).toEqual([]);
    o.stop();
  });
});
