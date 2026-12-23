import "@testing-library/jest-dom";
import { render, screen, fireEvent, within, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance, loading } from "../state/app-state.js";

const json = (data) => Promise.resolve(new Response(JSON.stringify(data), { status: 200 }));

describe("the backups of all instances", () => {
  beforeEach(() => {
    selectedInstance.set("inst");
    loading.set(false);
    globalThis.fetch = vi.fn((url) => json(url.endsWith("/backups/run") ? { done: ["inst"], failed: {} } : []));
  });
  afterEach(() => vi.unstubAllGlobals());

  const show = () => {
    const notify = { setLoading() {}, setError() {}, setSuccess: vi.fn() };
    const backups = createBackupsState({ backendUrl: "", notify, getSelectedInstance: () => "inst", getCurrentPage: () => "backups" });
    render(BackupsView, { backups, onOpenRestoreBackupModal() {}, onExecuteRestoreArchive() {} });
    return notify;
  };

  it("are below the instance's, and only run now", () => {
    show();
    const card = screen.getByTestId("all-instances-card");
    expect(card.compareDocumentPosition(document.getElementById("archives-section"))).toBe(Node.DOCUMENT_POSITION_PRECEDING);
    expect(within(card).getAllByRole("button").map((b) => b.textContent)).toEqual(["Snapshot All Instances", "Archive All Instances"]);
    expect(within(card).queryByRole("checkbox")).toBeNull();
  });

  it.each([
    ["Snapshot All Instances", "snapshot"],
    ["Archive All Instances", "archive"]
  ])("%s runs its job for all", async (name, job) => {
    const notify = show();
    await fireEvent.click(screen.getByRole("button", { name }));
    await waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith(`The ${job} is done for: inst.`));
    const run = globalThis.fetch.mock.calls.find(([url]) => url.endsWith("/backups/run"));
    expect(JSON.parse(run[1].body)).toEqual({ job });
  });
});
