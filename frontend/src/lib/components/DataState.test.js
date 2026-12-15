import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import { createRawSnippet } from "svelte";
import DataState from "./DataState.svelte";

const children = createRawSnippet(() => ({ render: () => "<p>the data</p>" }));

describe("DataState", () => {
  it("shows Loading… only while a request runs and nothing is there yet", () => {
    render(DataState, { loading: true, empty: true, children });
    expect(screen.getByRole("status")).toHaveTextContent("Loading…");
    expect(screen.queryByText("the data")).toBeNull();
  });

  it("keeps earlier data while it is refreshed", () => {
    render(DataState, { loading: true, empty: false, children });
    expect(screen.getByText("the data")).toBeInTheDocument();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  it("says plainly that there is nothing when empty and idle", () => {
    render(DataState, { empty: true, emptyText: "No users found.", children });
    expect(screen.getByText("No users found.")).toBeInTheDocument();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  it("shows the failure instead of the empty sentence, and retries", async () => {
    const onRetry = vi.fn();
    render(DataState, { error: "boom (reference a/b)", empty: true, emptyText: "No users found.", failedText: "Users could not be loaded.", onRetry, children });
    expect(screen.getByRole("alert")).toHaveTextContent("Users could not be loaded. boom");
    expect(screen.queryByText("No users found.")).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledOnce();
  });

  it("has no Try again button when the area has no fetch of its own", () => {
    render(DataState, { error: "boom", children });
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });
});
