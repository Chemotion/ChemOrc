import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance } from "../state/app-state.js";

const reply = (data, status = 200) => Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

const PERIODS = {
  snapshot: { daily: "0 2 * * *" },
  archive: { daily: "0 3 * * *" },
  prune: { daily: "0 4 * * *" }
};

describe("verified scheduled snapshots", () => {
  let schedule;
  let allSchedule;
  let posts;

  beforeEach(() => {
    selectedInstance.set("inst");
    schedule = { supported: true, snapshotEnabled: true, snapshotCron: "0 2 * * *", snapshotVerify: false, pruneEnabled: false, archiveEnabled: false, periods: PERIODS };
    allSchedule = { ...schedule };
    posts = [];
    globalThis.fetch = vi.fn((url, options) => {
      if (options && options.method === "POST") {
        posts.push({ url, body: JSON.parse(options.body) });
        return reply({ status: "success" });
      }
      if (url.endsWith("/api/instances/inst/backups/schedule")) return reply(schedule);
      if (url.endsWith("/api/system/backups/schedule")) return reply(allSchedule);
      return reply([]);
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  function setup() {
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    const backups = createBackupsState({ backendUrl: "", notify, getSelectedInstance: () => "inst", getCurrentPage: () => "backups" });
    render(BackupsView, { backups, onOpenRestoreBackupModal: () => {}, onExecuteRestoreArchive: () => {} });
    return backups;
  }

  it("shows the instance's setting and saves it with the schedule", async () => {
    schedule.snapshotVerify = true;
    const backups = setup();
    await backups.fetchBackupSchedule();
    const box = await screen.findByLabelText("Verify each scheduled snapshot");
    expect(box.checked).toBe(true);

    await fireEvent.click(box);
    expect(posts.length).toBe(0); // saved with the schedule, like the other choices
    await fireEvent.click(screen.getByRole("button", { name: "Save Schedule Configuration" }));
    await waitFor(() => expect(posts.length).toBe(1));
    expect(posts[0].url).toBe("/api/instances/inst/backups/schedule");
    expect(posts[0].body.snapshotVerify).toBe(false);
    expect(posts[0].body.snapshotEnabled).toBe(true);
  });

  it("offers no verify choice while snapshots are not scheduled", async () => {
    schedule.snapshotEnabled = false;
    const backups = setup();
    await backups.fetchBackupSchedule();
    expect(screen.queryByLabelText("Verify each scheduled snapshot")).toBeNull();
  });

  it("has the choice for the snapshots of all instances too", async () => {
    allSchedule.snapshotEnabled = true;
    const backups = setup();
    await backups.fetchAllInstancesSchedule();
    const box = await screen.findByLabelText("Verify the scheduled snapshots of all instances");
    expect(box.checked).toBe(false);
    await fireEvent.click(box);
    await waitFor(() => expect(posts.length).toBe(1));
    expect(posts[0].url).toBe("/api/system/backups/schedule");
    expect(posts[0].body.snapshotVerify).toBe(true);
  });
});
