import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/svelte";
import { createOperationProgress, elapsedText } from "./operation-progress.svelte.js";
import OperationProgress from "../components/OperationProgress.svelte";

const answer = (data) => new Response(JSON.stringify(data), { headers: { "Content-Type": "application/json" } });
const removing = { active: true, operation: "POST /x", title: "Removing unused images", step: "Removing image a:1", done: 3, total: 12, seconds: 75, lines: ["Deleted: sha256:1"] };

describe("what a running operation does", () => {
  const realFetch = globalThis.fetch;
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    globalThis.fetch = realFetch;
  });

  it("is asked every second until it is over", async () => {
    globalThis.fetch = vi.fn(async () => answer(removing));
    const p = createOperationProgress({ backendUrl: "" });
    p.start();
    expect(globalThis.fetch).not.toHaveBeenCalled(); // a quick one is over by then
    await vi.advanceTimersByTimeAsync(450);
    expect(p.now).toMatchObject({ title: "Removing unused images", done: 3, total: 12, elapsed: 75 });
    await vi.advanceTimersByTimeAsync(2000);
    expect(globalThis.fetch).toHaveBeenCalledTimes(3);
    p.stop();
    expect(p.now.title).toBe("");
    await vi.advanceTimersByTimeAsync(5000);
    expect(globalThis.fetch).toHaveBeenCalledTimes(3);
  });

  it("goes on counting the time when an answer is missing, and drops one that comes too late", async () => {
    let late;
    globalThis.fetch = vi.fn().mockResolvedValueOnce(answer(removing)).mockRejectedValueOnce(new Error("offline")).mockImplementation(() => new Promise((r) => (late = r)));
    const p = createOperationProgress({ backendUrl: "" });
    p.start();
    await vi.advanceTimersByTimeAsync(1500);
    expect(p.now).toMatchObject({ step: "Removing image a:1", elapsed: 76 });
    await vi.advanceTimersByTimeAsync(1000);
    p.stop();
    late(answer(removing));
    await vi.advanceTimersByTimeAsync(10);
    expect(p.now.title).toBe("");
  });
});

describe("a download that can be cancelled", () => {
  const realFetch = globalThis.fetch;
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    globalThis.fetch = realFetch;
  });
  const pulling = { ...removing, pulling: true, notice: "No progress for 5 min." };

  it("is cancelled once, through its own route", async () => {
    globalThis.fetch = vi.fn(async () => answer(pulling));
    const p = createOperationProgress({ backendUrl: "" });
    p.start();
    await vi.advanceTimersByTimeAsync(450);
    expect(p.now).toMatchObject({ pulling: true, notice: "No progress for 5 min.", cancelling: false });
    globalThis.fetch.mockClear();
    const first = p.now.cancelPull();
    p.now.cancelPull();
    expect(globalThis.fetch.mock.calls).toEqual([["/api/operations/current/cancel-pull", { method: "POST" }]]);
    await first;
    await vi.advanceTimersByTimeAsync(1000);
    expect(p.now.cancelling).toBe(true); // until it has ended
    p.stop();
  });

  it("can be tried again when the cancel failed", async () => {
    globalThis.fetch = vi.fn(async () => answer(pulling));
    const p = createOperationProgress({ backendUrl: "" });
    p.start();
    await vi.advanceTimersByTimeAsync(450);
    for (const failed of [() => Promise.resolve(new Response("{}", { status: 404 })), () => Promise.reject(new Error("offline"))]) {
      globalThis.fetch = vi.fn(failed);
      await p.now.cancelPull();
      expect(p.now.cancelling).toBe(false);
    }
    p.stop();
  });
});

describe("OperationProgress", () => {
  const progress = { ...removing, elapsed: 75 };
  it("shows the step, the count, the time and the output", () => {
    const { container } = render(OperationProgress, { progress });
    expect(screen.getByText("Removing image a:1")).toBeInTheDocument();
    expect(screen.getByText("3 of 12")).toBeInTheDocument();
    expect(screen.getByText("1:15")).toBeInTheDocument();
    expect(screen.getByText("Deleted: sha256:1")).toBeInTheDocument();
    expect(container.querySelector("progress").value).toBe(2); // two are done
  });

  it("offers to cancel only a download, and says when it stands still", async () => {
    const { rerender } = render(OperationProgress, { progress });
    expect(screen.queryByRole("button")).toBeNull();
    const cancelPull = vi.fn();
    const pulling = { ...progress, pulling: true, notice: "No progress for 5 min.", cancelPull };
    for (const line of [false, true]) {
      await rerender({ progress: pulling, line });
      expect(screen.getByRole("status")).toHaveTextContent("No progress for 5 min.");
      screen.getByRole("button", { name: "Cancel pull" }).click();
    }
    expect(cancelPull).toHaveBeenCalledTimes(2);
    await rerender({ progress: { ...pulling, cancelling: true }, line: false });
    expect(screen.getByRole("button", { name: "Cancelling…" })).toBeDisabled();
  });

  it("shows no bar when there is nothing to count, and one line where the output is shown anyway", () => {
    const { container } = render(OperationProgress, { progress: { ...progress, total: 0, done: 0, step: "", lines: [] }, line: true, fallback: "Working" });
    expect(container.textContent).toContain("Removing unused images");
    expect(container.querySelector("progress, pre")).toBeNull();
  });
});

it("writes the time like a clock", () => {
  expect([0, 9, 75, 3675].map(elapsedText)).toEqual(["0:00", "0:09", "1:15", "1:01:15"]);
});
