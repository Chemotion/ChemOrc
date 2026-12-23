import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, vi, afterEach } from "vitest";
import NoInstance from "./NoInstance.svelte";
import { instances } from "../state/app-state.js";

describe("the empty state of a page that needs an instance", () => {
  afterEach(() => instances.set([]));

  it("+ New Instance asks the page to open the new-instance form", async () => {
    const onNewInstance = vi.fn();
    render(NoInstance, { purpose: "to manage its users", onNewInstance });
    expect(screen.getByText(/Create one to manage its users/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "+ New Instance" }));
    expect(onNewInstance).toHaveBeenCalledTimes(1);
  });

  it("offers no button where the page has no way to create one", () => {
    instances.set(["alpha"]);
    render(NoInstance, { purpose: "to manage its users" });
    expect(screen.getByText(/Choose an instance with the button beside the title/)).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
