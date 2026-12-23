import "@testing-library/jest-dom";
import { render, screen, within, fireEvent } from "@testing-library/svelte";
import { mount, unmount, tick } from "svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import InstanceView from "./InstanceView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance, selectedInstanceStatus, selectedInstanceRetired, selectedInstanceUpgradeRequired, loading } from "../state/app-state.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const refused = () => json({ status: "upgrade-required", error: "ELN 3: upgrade first" }, 412);
const SCHEDULE = { supported: true, snapshotEnabled: true, snapshotCron: "0 2 * * *", archiveEnabled: false, archiveCron: "", periods: {}, pruneJobs: {}, pruneDefaults: {}, prunes: {} };

describe("the Backups page of an instance below the ELN version chemOrc manages", () => {
  const orig = globalThis.fetch;
  beforeEach(() => {
    selectedInstance.set("inst");
    selectedInstanceRetired.set("");
    selectedInstanceUpgradeRequired.set("ELN 3: upgrade first");
    loading.set(false);
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (/\/backups\/(encryption|location|folder)/.test(url) || (options.method || "GET") !== "GET") return refused();
      if (url.endsWith("/backups/schedule")) return json(SCHEDULE);
      if (url.includes("/backups/retention")) return json({ retention: { keepDays: 7 }, defaults: { keepDays: 7 } });
      return json([]);
    });
  });
  afterEach(() => {
    globalThis.fetch = orig;
    selectedInstanceUpgradeRequired.set("");
  });

  it("says its settings need the upgrade instead of offering Retry and live Save buttons", async () => {
    const notify = { setLoading() {}, setError() {}, setSuccess() {} };
    const backups = createBackupsState({ backendUrl: "", notify, getSelectedInstance: () => "inst", getCurrentPage: () => "backups" });
    render(BackupsView, { backups, onOpenRestoreBackupModal() {}, onExecuteRestoreArchive() {} });
    await backups.fetchBackupSchedule();
    await backups.fetchPlaces();
    await backups.fetchBackupEncryption();
    expect(screen.getAllByTestId("settings-locked").length).toBeGreaterThanOrEqual(5);
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    // what the server would refuse is not asked for
    expect(globalThis.fetch.mock.calls.map(([url]) => url).filter((url) => /backups\/(location|encryption)/.test(url))).toEqual([]);
    expect(within(document.getElementById("archive-retention-section")).getByRole("heading", { name: "On this computer" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save Schedule" })).toBeDisabled();
    expect(within(document.getElementById("settings-schedule")).getByLabelText("Archives made here:")).toBeDisabled();
  });
});

describe("a retired instance", () => {
  const orig = globalThis.fetch;
  beforeEach(() => {
    selectedInstance.set("inst");
    selectedInstanceUpgradeRequired.set("");
    selectedInstanceRetired.set("inst-2");
    loading.set(false);
    globalThis.fetch = vi.fn(() => json([{ timestampStr: "20261202-020000", id: "a1", full: true, keep: true, reason: "newest" }]));
  });
  afterEach(() => {
    globalThis.fetch = orig;
    selectedInstanceRetired.set("");
  });

  it("cannot start a restore or an archive from the Backups page", async () => {
    const notify = { setLoading() {}, setError() {}, setSuccess() {} };
    const backups = createBackupsState({ backendUrl: "", notify, getSelectedInstance: () => "inst", getCurrentPage: () => "backups" });
    render(BackupsView, { backups, onOpenRestoreBackupModal() {}, onExecuteRestoreArchive() {} });
    await backups.fetchBackupsList();
    await tick();
    for (const name of ["Full Snapshot", "Archive"]) expect(screen.getByRole("button", { name })).toBeDisabled();
    for (const tab of screen.getAllByRole("tab")) {
      await fireEvent.click(tab);
      const restores = screen.getAllByRole("button", { name: /^Restore / });
      expect(restores.length).toBeGreaterThan(0);
      for (const b of restores) expect(b).toBeDisabled();
    }
  });
});

describe("the Instance page of an instance below that version", () => {
  beforeEach(() => {
    globalThis.fetch = vi.fn(() => json({}));
    selectedInstance.set("inst");
    selectedInstanceStatus.set("Down");
    selectedInstanceRetired.set("");
    selectedInstanceUpgradeRequired.set("ELN 3: upgrade first");
    loading.set(false);
  });
  afterEach(() => selectedInstanceUpgradeRequired.set(""));

  it("can still restore from a backup: it is how a failed upgrade is rolled back", async () => {
    const component = mount(InstanceView, { target: document.body, props: { address: "http://localhost:4000" } });
    await tick();
    expect(screen.getByRole("button", { name: "Restore from Backup" })).not.toBeDisabled();
    expect(screen.getByRole("button", { name: "Duplicate" })).toBeDisabled();
    unmount(component);
  });
});
