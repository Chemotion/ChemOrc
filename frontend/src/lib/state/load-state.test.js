import { describe, it, expect, vi, afterEach } from "vitest";
import { createLoad, getJSON } from "./load-state.svelte.js";

const defer = () => {
  let resolve, reject;
  const promise = new Promise((a, b) => ((resolve = a), (reject = b)));
  return { promise, resolve, reject };
};

describe("createLoad", () => {
  it("runs loading -> data", async () => {
    const l = createLoad();
    const d = defer();
    let got;
    const p = l.load(() => d.promise, (x) => (got = x));
    expect(l.loading).toBe(true);
    d.resolve([1]);
    await p;
    expect(l.loading).toBe(false);
    expect(got).toEqual([1]);
    expect(l.error).toBe("");
  });

  it("keeps the error of a failure and clears it on the next run", async () => {
    const l = createLoad();
    await l.load(() => Promise.reject(new Error("down")), () => {});
    expect(l.error).toBe("down");
    expect(l.loading).toBe(false);
    await l.load(() => Promise.resolve(1), () => {});
    expect(l.error).toBe("");
  });

  it("drops a late answer after reset or a newer run", async () => {
    const l = createLoad();
    const old = defer();
    const apply = vi.fn();
    const p = l.load(() => old.promise, apply);
    l.reset();
    expect(l.loading).toBe(false);
    old.resolve("former");
    await p;
    expect(apply).not.toHaveBeenCalled();

    const a = defer();
    const b = defer();
    const pa = l.load(() => a.promise, apply);
    const pb = l.load(() => b.promise, apply);
    b.resolve("new");
    await pb;
    a.resolve("old");
    await pa;
    expect(apply).toHaveBeenCalledTimes(1);
    expect(apply).toHaveBeenCalledWith("new");
  });
});

describe("getJSON", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  it("throws the server's error with its reference", async () => {
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response(JSON.stringify({ error: "nope", ref: "r/1" }), { status: 500 })));
    await expect(getJSON("/x")).rejects.toThrow("nope (reference r/1)");
  });
  it("returns the parsed body", async () => {
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response("[1]", { status: 200 })));
    expect(await getJSON("/x")).toEqual([1]);
  });
});
