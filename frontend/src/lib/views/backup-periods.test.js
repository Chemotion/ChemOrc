import { render, screen } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance } from "../state/app-state.js";

const reply = (data, status = 200) =>
  Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

const PERIODS = {
  snapshot: { hourly: "0 * * * *", daily: "0 2 * * *", weekly: "0 2 * * 0", monthly: "0 2 1 * *" },
  archive: { hourly: "30 * * * *", daily: "0 3 * * *", weekly: "0 3 * * 0", monthly: "0 3 1 * *" },
  prune: { hourly: "45 * * * *", daily: "0 4 * * *", weekly: "0 4 * * 0", monthly: "0 4 1 * *" },
  prune_archive_local: { hourly: "55 * * * *", daily: "30 4 * * *", weekly: "30 4 * * 0", monthly: "30 4 1 * *" }
};
const PRUNE_JOBS = { "snapshot-local": "prune", "archive-local": "prune_archive_local" };

describe("backup schedule periods", () => {
  let schedule;

  beforeEach(() => {
    selectedInstance.set("inst");
    schedule = {
      supported: true,
      snapshotEnabled: true,
      snapshotCron: "0 2 * * 0",
      archiveEnabled: false,
      archiveCron: "",
      prunes: { "snapshot-local": { enabled: true, cron: "0 4 * * *" }, "archive-local": { enabled: true, cron: "30 4 * * 0" } },
      periods: PERIODS,
      pruneJobs: PRUNE_JOBS
    };
    globalThis.fetch = vi.fn((url) => {
      if (url.endsWith("/api/instances/inst/backups/schedule")) return reply(schedule);
      if (url.endsWith("/api/system/backups/schedule")) return reply(schedule);
      if (url.includes("/backups/location")) return reply({ location: "", local: true });
      return reply([]);
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  function setup() {
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    const backups = createBackupsState({
      backendUrl: "",
      notify,
      getSelectedInstance: () => "inst",
      getCurrentPage: () => "backups"
    });
    render(BackupsView, { backups, onOpenRestoreBackupModal: () => {}, onExecuteRestoreArchive: () => {} });
    return backups;
  }

  it("shows a weekly snapshot and a daily prune as such, not as custom", async () => {
    const backups = setup();
    await backups.fetchBackupSchedule();
    expect(backups.backupPeriodicity).toBe("weekly");
    expect(backups.prunePeriodOf("snapshot-local")).toBe("daily");
    expect(backups.prunePeriodOf("archive-local")).toBe("weekly");
    expect(backups.prunePeriodOf("archive-remote")).toBe("disabled");
  });

  it("labels each job's options with that job's time", async () => {
    const backups = setup();
    await backups.fetchBackupSchedule();
    // the places of a kind are known once where it is kept was read
    await backups.fetchPlaces();
    const prune = await screen.findByLabelText("Clean-up (deletes the old ones):", { selector: "#prune-snapshot-local-select" });
    const labels = [...prune.querySelectorAll("option")].map((o) => o.textContent);
    expect(labels).toContain("Daily (at 4:00)");
    expect(labels).toContain("Weekly (Sunday at 4:00)");
    expect(labels).toContain("Hourly (at :45)");
    const archivePrune = screen.getByLabelText("Clean-up (deletes the old ones):", { selector: "#prune-archive-local-select" });
    expect([...archivePrune.querySelectorAll("option")].map((o) => o.textContent)).toContain("Weekly (Sunday at 4:30)");
    const snap = screen.getByLabelText("Snapshots taken here:", { selector: "#backup-period-select" });
    expect([...snap.querySelectorAll("option")].map((o) => o.textContent)).toContain("Daily (at 2:00)");
  });

  it("sets the cron of the chosen period from the table", async () => {
    const backups = setup();
    await backups.fetchBackupSchedule();
    backups.handlePruneChange("snapshot-local", "monthly");
    expect(backups.pruneOf("snapshot-local")).toEqual({ enabled: true, cron: "0 4 1 * *" });
    backups.handlePruneChange("archive-local", "disabled");
    expect(backups.pruneOf("archive-local").enabled).toBe(false);
    backups.handleBackupPeriodicityChange("hourly");
    expect(backups.backupCronValue).toBe("0 * * * *");
  });

  it("sets any period of the archives, and leaves a clean-up that was off when they are on already", async () => {
    schedule.archiveEnabled = true;
    schedule.archiveCron = "0 3 * * 0";
    const backups = setup();
    await backups.fetchBackupSchedule();
    expect(backups.archivePeriodicity).toBe("weekly");
    const before = backups.pruneOf("archive-local");
    backups.handleArchivePeriodicityChange("monthly");
    expect(backups.archiveCronValue).toBe("0 3 1 * *");
    expect(backups.pruneOf("archive-local")).toEqual(before);
    expect(backups.scheduleUnsaved).toBe(true);
    backups.handleArchivePeriodicityChange("custom");
    expect(backups.archiveCronValue).toBe("0 3 1 * *");
    backups.archiveCronValue = "15 5 * * 6";
    await backups.fetchBackupSchedule({ keepDrafts: true });
    expect(backups.archivePeriodicity).toBe("custom");
    expect(backups.archiveCronValue).toBe("15 5 * * 6");
  });

  it("starts a prune with the period the server names for its place, and knows the places from the server", async () => {
    schedule.prunes = {};
    schedule.pruneJobs = { "snapshot-local": "prune", "archive-local": "prune_archive_local", "archive-remote": "prune_archive_local" };
    schedule.pruneDefaults = { "snapshot-local": "daily", "archive-local": "weekly", "archive-remote": "weekly" };
    const backups = setup();
    await backups.fetchBackupSchedule();
    expect(backups.pruneOf("archive-local")).toEqual({ enabled: false, cron: "30 4 * * 0" });
    expect(backups.pruneOf("snapshot-local")).toEqual({ enabled: false, cron: "0 4 * * *" });
    expect(backups.pruneOf("archive-remote")).toEqual({ enabled: false, cron: "30 4 * * 0" });
    backups.handlePruneChange("archive-local", "weekly");
    expect(backups.pruneOf("archive-local")).toEqual({ enabled: true, cron: "30 4 * * 0" });
  });

  it("names no period of its own when the server names none", async () => {
    schedule.prunes = {};
    schedule.pruneDefaults = {};
    const backups = setup();
    await backups.fetchBackupSchedule();
    expect(backups.pruneOf("archive-local").cron).toBe("");
  });
});
