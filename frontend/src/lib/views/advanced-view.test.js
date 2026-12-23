import { render, screen, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import AdvancedView from "./AdvancedView.svelte";
import { createSettingsState } from "../state/system-settings.svelte.js";
import { createSystemToolsState } from "../state/system-tools.svelte.js";

const reply = (data) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(data) });

describe("the Advanced page", () => {
  let settings;
  let tools;

  beforeEach(() => {
    globalThis.fetch = vi.fn((url) => {
      if (url === "/api/system/addresses") return reply({ addresses: [], airgapped: false });
      if (url === "/api/system/cleanup/images") return reply({ tracked: [], untracked: [] });
      if (url === "/api/system/history") return reply({ enabled: false, repoExists: false, entries: [] });
      return reply([]);
    });
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    settings = createSettingsState({ backendUrl: "", notify });
    tools = createSystemToolsState({ backendUrl: "", notify });
  });
  afterEach(() => vi.unstubAllGlobals());

  it("opens with the warning, then the history, then the cleanup", () => {
    render(AdvancedView, { settings, tools });
    const warning = screen.getByTestId("advanced-warning");
    expect(warning.textContent.replace(/\s+/g, " ").trim()).toContain(
      "Warning: Operations on this page can permanently break your installation. Avoid these unless explicitly suggested by Chemotion Support."
    );
    const history = screen.getByTestId("history-panel");
    const cleanup = screen.getByTestId("cleanup-panel");
    // document order: warning, history, cleanup
    expect(warning.compareDocumentPosition(history) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(history.compareDocumentPosition(cleanup) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // and the outgoing addresses after the cleanup
    expect(cleanup.compareDocumentPosition(screen.getByTestId("addresses-panel")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("has one Cleanup block with the two steps of system maintain cleanup, in its order", () => {
    render(AdvancedView, { settings, tools });
    const cleanup = screen.getByTestId("cleanup-panel");
    expect(within(cleanup).getByRole("heading", { name: "Cleanup" })).toBeInTheDocument();
    const steps = within(cleanup).getAllByTestId("cleanup-step");
    expect(steps.map((s) => s.querySelector("h4").textContent)).toEqual([
      "1. Stale Docker resources",
      "2. Retired instances"
    ]);
    // one Scan for the stale resources, images included; it runs as the page opens
    expect(within(steps[0]).getAllByRole("button", { name: /^Scan/ }).map((b) => b.textContent.trim())).toEqual(["Scanning Stale Resources"]);
    expect(within(steps[0]).getByTestId("image-cleanup")).toBeInTheDocument();
    expect(within(steps[1]).getByRole("button", { name: "Scan Retired" })).toBeInTheDocument();
    // the three old panels are gone: no other cleanup headings
    expect(screen.queryByText("Stale Docker Resources Cleanup")).not.toBeInTheDocument();
    expect(screen.queryByText("Unused Chemotion Images")).not.toBeInTheDocument();
  });
});
