import { render, screen } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { tick, mount, unmount } from "svelte";
import BackupsPage from "./BackupsPage.svelte";
import InstanceView from "./InstanceView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance, selectedInstanceRetired, selectedInstanceUpgradeRequired, selectedInstanceBackupFreshness, instances } from "../state/app-state.js";

const newBackups = () => {
  const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
  return createBackupsState({ backendUrl: "", notify, getSelectedInstance: () => "first", getCurrentPage: () => "backups" });
};

beforeEach(() => {
  globalThis.fetch = vi.fn(() => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve([]) }));
  selectedInstance.set("first");
  selectedInstanceRetired.set(null);
  selectedInstanceUpgradeRequired.set("");
});
afterEach(() => {
  vi.unstubAllGlobals();
  selectedInstanceRetired.set(null);
  selectedInstanceUpgradeRequired.set("");
  instances.set([]);
});

describe("the Backups page", () => {
  it("names the selected instance and follows another selection", async () => {
    render(BackupsPage, { backups: newBackups() });
    expect(await screen.findByRole("heading", { name: "Backups of first", level: 2 })).toBeInTheDocument();
    selectedInstance.set("second");
    await tick();
    expect(await screen.findByRole("heading", { name: "Backups of second", level: 2 })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Backups of first" })).toBeNull();
  });

  it("says that no instance is selected and offers to create one", async () => {
    selectedInstance.set("");
    const onNewInstance = vi.fn();
    render(BackupsPage, { backups: newBackups(), onNewInstance });
    expect(screen.getByTestId("no-instance")).toHaveTextContent("to see and manage its backups");
    expect(screen.queryByTestId("backups-block")).toBeNull();
    screen.getByRole("button", { name: "+ New Instance" }).click();
    expect(onNewInstance).toHaveBeenCalled();
  });

  it("says why the buttons of a retired or outdated instance are off", async () => {
    selectedInstanceRetired.set({ since: "2026-12-07", replacedBy: "fresh" });
    selectedInstanceUpgradeRequired.set("ELN 3: upgrade first");
    render(BackupsPage, { backups: newBackups() });
    expect(screen.getByText(/replaced this instance on 2026-12-07/)).toBeInTheDocument();
    expect(screen.getByText("ELN 3: upgrade first", { exact: false })).toBeInTheDocument();
  });
});

describe("Refresh beside the heading", () => {
  const json = (data) => Promise.resolve(new Response(JSON.stringify(data), { status: 200 }));
  const schedule = { supported: true, snapshotEnabled: true, snapshotCron: "0 2 * * *", prunes: {}, periods: {} };

  it("reads both places, where they are and the schedule again, keeping what is not saved", async () => {
    let read = [];
    let release;
    let held = false;
    globalThis.fetch = vi.fn((url) => {
      const path = url.replace("/api/instances/first/", "");
      read.push(path);
      if (path === "backups?type=snapshot" && held) return new Promise((done) => (release = () => done(json([]))));
      if (path === "backups/location?kind=snapshot") return json({ location: "s3:https://s3.example.org/eln", local: true });
      if (path === "backups/location") return json({ location: "", local: true });
      if (path === "backups/schedule") return json(schedule);
      if (path.startsWith("backups/folder") || path === "backups/verify" || url.startsWith("/api/system/")) return json({});
      return json([]);
    });
    const onStatus = vi.fn();
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    const backups = createBackupsState({ backendUrl: "", notify, getSelectedInstance: () => "first", getCurrentPage: () => "backups", onArchiveLocationChanged: onStatus });
    render(BackupsPage, { backups });
    await backups.fetchBackupSchedule();
    backups.snapshotVerify = true;

    read = [];
    held = true;
    const button = screen.getByRole("button", { name: "Refresh" });
    button.click();
    await tick();
    expect(button).toBeDisabled();
    await vi.waitFor(() => expect(release).toBeDefined());
    release();
    await vi.waitFor(() => expect(button).toBeEnabled());

    for (const path of ["backups?type=snapshot", "backups?type=archive", "backups?type=remote-snapshot", "backups/location?kind=snapshot", "backups/location", "backups/schedule", "/api/system/backups/schedule"]) {
      expect(read.filter((r) => r === path)).toHaveLength(1);
    }
    expect(onStatus).toHaveBeenCalledOnce();
    expect(backups.snapshotVerify).toBe(true);
    expect(backups.scheduleUnsaved).toBe(true);
  });
});

describe("the Instance page", () => {
  it("has no backups block", () => {
    render(InstanceView, {});
    expect(screen.queryByTestId("backups-block")).toBeNull();
    expect(screen.queryByRole("heading", { name: "Backups of first" })).toBeNull();
  });
});

describe("the backup ages on the Instance page", () => {
  afterEach(() => selectedInstanceBackupFreshness.set(null));

  it("lead to the Backups page", async () => {
    selectedInstanceBackupFreshness.set({ limit: "7 days" });
    const opened = vi.fn();
    const component = mount(InstanceView, { target: document.body, props: {}, events: { openBackups: opened } });
    await tick();
    screen.getByRole("button", { name: "Open Backups" }).click();
    expect(opened).toHaveBeenCalled();
    unmount(component);
  });
});
