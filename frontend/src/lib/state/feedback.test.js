import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { createFeedback } from "./feedback.svelte.js";

describe("the messages and the loading state of the page", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("is loading until the last request has ended", () => {
    const f = createFeedback();
    f.notify.setLoading(true);
    f.notify.setLoading(true);
    f.notify.setLoading(false);
    expect(f.loading).toBe(true);
    f.notify.setLoading(false);
    expect(f.loading).toBe(false);
  });

  it("takes a success message away after 5 s, counted from the last one, and leaves an error", () => {
    const f = createFeedback();
    f.notify.setError("broken");
    f.notify.setSuccess("one");
    vi.advanceTimersByTime(4000);
    f.success = "two";
    vi.advanceTimersByTime(4000);
    expect(f.success).toBe("two");
    vi.advanceTimersByTime(1000);
    expect(f.success).toBe("");
    expect(f.error).toBe("broken");
  });

  it("leaves no timer behind once the page is left or the message is gone", () => {
    const f = createFeedback();
    f.success = "one";
    f.stop();
    expect(vi.getTimerCount()).toBe(0);
    f.success = "two";
    f.clear();
    expect(vi.getTimerCount()).toBe(0);
  });
});
