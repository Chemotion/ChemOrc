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
  prune: { hourly: "45 * * * *", daily: "0 4 * * *", weekly: "0 4 * * 0", monthly: "0 4 1 * *" }
};

describe("backup schedule periods", () => {
  let schedule;

  beforeEach(() => {
    selectedInstance.set("inst");
    schedule = {
      supported: true,
      snapshotEnabled: true,
      snapshotCron: "0 2 * * 0",
      pruneEnabled: true,
      pruneCron: "0 4 * * *",
      archiveEnabled: false,
      archiveCron: "",
      periods: PERIODS
    };
    globalThis.fetch = vi.fn((url) => {
      if (url.endsWith("/api/instances/inst/backups/schedule")) return reply(schedule);
      if (url.endsWith("/api/system/backups/schedule")) return reply(schedule);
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
    expect(backups.prunePeriodicity).toBe("daily");
  });

  it("labels each job's options with that job's time", async () => {
    const backups = setup();
    await backups.fetchBackupSchedule();
    const prune = await screen.findByLabelText("Periodicity:", { selector: "#prune-period-select" });
    const labels = [...prune.querySelectorAll("option")].map((o) => o.textContent);
    expect(labels).toContain("Daily (at 4:00)");
    expect(labels).toContain("Weekly (Sunday at 4:00)");
    expect(labels).toContain("Hourly (at :45)");
    const snap = screen.getByLabelText("Periodicity:", { selector: "#backup-period-select" });
    expect([...snap.querySelectorAll("option")].map((o) => o.textContent)).toContain("Daily (at 2:00)");
  });

  it("sets the cron of the chosen period from the table", async () => {
    const backups = setup();
    await backups.fetchBackupSchedule();
    backups.handlePrunePeriodicityChange("monthly");
    expect(backups.pruneCronValue).toBe("0 4 1 * *");
    backups.handleBackupPeriodicityChange("hourly");
    expect(backups.backupCronValue).toBe("0 * * * *");
  });
});
