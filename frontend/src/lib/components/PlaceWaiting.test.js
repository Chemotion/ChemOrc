import "@testing-library/jest-dom";
import { render, screen } from "@testing-library/svelte";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { tick } from "svelte";
import PlaceWaiting from "./PlaceWaiting.svelte";

describe("PlaceWaiting", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("shows nothing while no request is in flight", () => {
    render(PlaceWaiting, { working: false, seconds: 20 });
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("counts the seconds against the limit the API gave", async () => {
    const view = render(PlaceWaiting, { working: true, seconds: 20 });
    expect(screen.getByRole("status")).toHaveTextContent("Checking the place… 0 s of up to 20 s");
    await vi.advanceTimersByTimeAsync(12000);
    expect(screen.getByRole("status")).toHaveTextContent("12 s of up to 20 s");
    await view.rerender({ working: false, seconds: 20 });
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("starts again from zero for the next request and stops at the limit", async () => {
    const view = render(PlaceWaiting, { working: true, seconds: 5 });
    await vi.advanceTimersByTimeAsync(9000);
    expect(screen.getByRole("status")).toHaveTextContent("5 s of up to 5 s");
    await view.rerender({ working: false, seconds: 5 });
    await view.rerender({ working: true, seconds: 5 });
    await tick();
    expect(screen.getByRole("status")).toHaveTextContent("0 s of up to 5 s");
  });

  it("says only that it is checking when the limit is not known", () => {
    render(PlaceWaiting, { working: true });
    expect(screen.getByRole("status")).toHaveTextContent(/^Checking the place…$/);
  });
});
