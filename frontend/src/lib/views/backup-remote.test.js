import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance } from "../state/app-state.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));

const PERIODS = {
  snapshot: { hourly: "0 * * * *", daily: "0 2 * * *", weekly: "0 2 * * 0", monthly: "0 2 1 * *" },
  archive: { hourly: "30 * * * *", daily: "0 3 * * *", weekly: "0 3 * * 0", monthly: "0 3 1 * *" },
  prune: { hourly: "45 * * * *", daily: "0 4 * * *", weekly: "0 4 * * 0", monthly: "0 4 1 * *" },
  prune_snapshot_remote: { hourly: "50 * * * *", daily: "15 4 * * *", weekly: "15 4 * * 0", monthly: "15 4 1 * *" }
};
const PRUNE_TABLES = { pruneJobs: { "snapshot-local": "prune", "snapshot-remote": "prune_snapshot_remote" }, pruneDefaults: { "snapshot-remote": "daily" } };
const SNAP_AT = "s3:https://s3.example.org/bucket/eln-snapshots";
const RETENTION = { retention: { keepDays: 7, keepWeekly: 4, keepMonthly: 12 }, defaults: { keepDays: 7, keepWeekly: 4, keepMonthly: 12 }, weeklyUntilDays: 90 };

// the Snapshots tab of the list, and the settings of where and when
const snapshots = () => within(document.getElementById("snapshots-section"));
const places = () => within(document.getElementById("snapshot-location-section"));
const schedulePart = () => within(document.getElementById("settings-schedule"));
const row = (stamp) => document.querySelector(`tr[data-backup="${stamp}"]`);

describe("the backups kept at a remote place", () => {
  const orig = globalThis.fetch;
  let calls;
  let snapPlace;
  let archPlace;
  let schedule;
  let opened;
  let whereHere;

  function setup() {
    const notify = { setLoading() {}, setError: vi.fn(), setSuccess: vi.fn() };
    const backups = createBackupsState({ backendUrl: "", notify, getSelectedInstance: () => "inst", getCurrentPage: () => "backups" });
    opened = [];
    render(BackupsView, { backups, onOpenRestoreBackupModal() {}, onExecuteRestoreArchive: (id, remote) => opened.push({ id, remote }) });
    return { backups, notify };
  }

  beforeEach(() => {
    selectedInstance.set("inst");
    calls = [];
    whereHere = ["unsent", "both"];
    archPlace = { kind: "archive", location: "", local: true, folder: "/w/archive", set: [], backends: [] };
    snapPlace = { kind: "snapshot", location: SNAP_AT, local: true, folder: "/w/backup", set: ["AWS_ACCESS_KEY_ID"], backends: [] };
    schedule = { supported: true, snapshotEnabled: true, snapshotCron: "0 2 * * *", archiveEnabled: false, archiveCron: "", periods: PERIODS, ...PRUNE_TABLES };
    globalThis.fetch = vi.fn((url, options = {}) => {
      const method = options.method || "GET";
      const body = options.body ? JSON.parse(options.body) : undefined;
      calls.push({ method, url, body });
      if (url.endsWith("/backups/location?kind=snapshot")) return json(snapPlace);
      if (url.endsWith("/backups/location")) return json(archPlace);
      if (url.endsWith("/backups/location/local")) {
        snapPlace = { ...snapPlace, local: body.local };
        return json(snapPlace);
      }
      if (url.endsWith("/backups?type=remote-snapshot")) {
        return json([
          { id: "feedface01", stamp: "20261210-050000", time: "2026-12-10T05:00:00Z", full: true, keep: true, reason: "newest", elnVersion: "4.0.2", where: "both" },
          { id: "feedface02", stamp: "20261201-050000", time: "2026-12-01T05:00:00Z", full: true, keep: false, reason: "past the retention", elnVersion: "4.0.2", where: "there" }
        ]);
      }
      if (url.endsWith("/backups?type=snapshot")) {
        return json([
          { timestampStr: "20261211-050000", elnVersion: "4.0.2", full: true, keep: true, reason: "newest", where: whereHere[0] },
          { timestampStr: "20261210-050000", elnVersion: "4.0.2", full: true, keep: true, reason: "daily", where: whereHere[1] }
        ]);
      }
      if (url.includes("/backups/retention")) return json({ ...RETENTION, own: url.includes("place=snapshot-local") });
      if (url.endsWith("/backups/schedule") && method === "GET") return json(schedule);
      if (url.endsWith("/backup")) return json({ status: "success", message: "Snapshot 20261211-050000 sent to the remote place." });
      return json([]);
    });
  });
  afterEach(() => (globalThis.fetch = orig));

  it("names each kind with its one-line explanation", async () => {
    setup();
    expect(screen.getByText("Snapshot — a full copy, restored in one step")).toBeInTheDocument();
    expect(screen.getByText("Archive — an incremental, encrypted history")).toBeInTheDocument();
  });

  it("offers the snapshot schedule as one choice, with Disabled among the periods", async () => {
    const { backups } = setup();
    await backups.fetchBackupSchedule();
    const select = await schedulePart().findByLabelText("Snapshots taken here:");
    expect([...select.querySelectorAll("option")].map((o) => o.value)).toEqual(["disabled", "hourly", "daily", "weekly", "monthly", "custom"]);
    expect(document.getElementById("backup-enabled-toggle")).toBeNull();
    await fireEvent.change(select, { target: { value: "disabled" } });
    expect(backups.backupCronEnabled).toBe(false);
    expect(schedulePart().queryByText("Verify each scheduled snapshot")).toBeNull();
  });

  it("lists what is at the remote place, and restores a set from there", async () => {
    const { backups } = setup();
    await backups.fetchPlaces();
    await waitFor(() => expect(row("20261201-050000")).not.toBeNull());
    expect(row("20261201-050000")).toHaveTextContent("deleted by the next clean-up");
    expect(row("20261201-050000")).toHaveTextContent("at the remote place: past the retention");
    await fireEvent.click(snapshots().getByRole("button", { name: "Restore 20261201-050000" }));
    expect(opened).toEqual([{ id: "", remote: { kind: "snapshot", stamp: "20261201-050000", location: SNAP_AT } }]);

    await fireEvent.click(snapshots().getByRole("button", { name: "Delete Old Snapshots Now" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.url.endsWith("/backups/prune?type=remote-snapshot"))).toBe(true));
    // nothing of this computer is marked: it is not asked to delete here
    expect(calls.some((c) => c.method === "POST" && c.url.endsWith("/backups/prune"))).toBe(false);
  });

  it("says where each set is, and which one is not sent yet", async () => {
    const { backups } = setup();
    await backups.fetchPlaces();
    await backups.fetchBackupsList();
    await waitFor(() => expect(row("20261201-050000")).not.toBeNull());
    expect(row("20261211-050000")).toHaveTextContent("this computer, not sent yet");
    expect(row("20261210-050000")).toHaveTextContent("both");
    expect(document.querySelectorAll('tr[data-backup="20261210-050000"]')).toHaveLength(1);
    expect(row("20261201-050000")).toHaveTextContent("remote");
    expect(document.getElementById("snapshot-where-note")).toBeNull();
  });

  it("says so above the list when the remote place did not answer", async () => {
    whereHere = ["", ""];
    const { backups } = setup();
    const answer = globalThis.fetch.getMockImplementation();
    globalThis.fetch.mockImplementation((url, options = {}) => (url.endsWith("type=remote-snapshot") ? json({ error: "no answer" }, 502) : answer(url, options)));
    await backups.fetchPlaces();
    await backups.fetchBackupsList();
    await waitFor(() => expect(row("20261211-050000")).not.toBeNull());
    await waitFor(() => expect(document.getElementById("snapshot-where-note")).toHaveTextContent("The remote place did not answer, so where each snapshot is was not checked."));
    expect(row("20261211-050000")).toHaveTextContent("not checked");
  });

  it("has no sending of its own: a snapshot run sends there, and the snapshots are kept only there on request", async () => {
    const { backups } = setup();
    await backups.fetchPlaces();
    await backups.fetchBackupSchedule();
    expect(await schedulePart().findByLabelText("Snapshots taken here and sent to the remote place:")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Send a Snapshot Now" })).toBeNull();
    expect(document.getElementById("snapshot-run-note")).toHaveTextContent("Each snapshot run sends the set it takes there, with any full set an earlier run could not send.");

    await fireEvent.change(places().getByLabelText("Kept"), { target: { value: "only" } });
    await waitFor(() => expect(calls.find((c) => c.url.endsWith("/backups/location/local"))?.body).toEqual({ kind: "snapshot", local: false }));
    await waitFor(() => expect(places().getByLabelText("Kept")).toHaveValue("only"));
    expect(await schedulePart().findByLabelText("Snapshots sent to the remote place:")).toBeInTheDocument();
    expect(document.getElementById("snapshot-run-note")).toHaveTextContent("and removes it here");
  });

  it("shows the error when the change of where the snapshots are kept cannot be sent", async () => {
    const { backups, notify } = setup();
    await backups.fetchPlaces();
    const answer = globalThis.fetch.getMockImplementation();
    globalThis.fetch.mockImplementation((url, options = {}) => (url.endsWith("/backups/location/local") ? Promise.reject(new Error("offline")) : answer(url, options)));
    await fireEvent.change(await places().findByLabelText("Kept"), { target: { value: "only" } });
    await waitFor(() => expect(notify.setError).toHaveBeenCalledWith("Request failed: offline"));
  });

  it("does not read the archives at a remote place twice when they are kept only there", async () => {
    archPlace = { ...archPlace, location: "restic:s3:https://s3.example.org/bucket/arch", local: false };
    const { backups } = setup();
    await backups.fetchPlaces();
    await waitFor(() => expect(row("20261201-050000")).not.toBeNull());
    expect(calls.some((c) => c.url.endsWith("/backups?type=remote-archive"))).toBe(false);
    archPlace = { ...archPlace, local: true };
    await backups.fetchPlaces();
    await waitFor(() => expect(calls.some((c) => c.url.endsWith("/backups?type=remote-archive"))).toBe(true));
  });

  it("does not switch on the pruning of the archives here when they are kept only at the remote place", async () => {
    archPlace = { ...archPlace, location: "restic:s3:https://s3.example.org/bucket/arch", local: false };
    const { backups } = setup();
    await backups.fetchPlaces();
    await backups.fetchBackupSchedule();
    backups.handleArchivePeriodicityChange("daily");
    await backups.saveBackupSchedule();
    const saved = calls.find((c) => c.method === "POST" && c.url.endsWith("/backups/schedule"));
    expect(saved.body.archiveEnabled).toBe(true);
    expect(saved.body.prunes["archive-local"]?.enabled).toBeFalsy();
  });

  it("the archive period changes the draft only: nothing is saved, and other unsaved edits stay", async () => {
    const { backups } = setup();
    await backups.fetchPlaces();
    await backups.fetchBackupSchedule();
    backups.backupCronValue = "5 1 * * *";
    calls = [];
    backups.handleArchivePeriodicityChange("daily");
    expect(calls.some((c) => c.method === "POST")).toBe(false);
    expect(backups.archiveCronEnabled).toBe(true);
    expect(backups.backupCronValue).toBe("5 1 * * *");
    await backups.saveBackupSchedule();
    expect(calls.find((c) => c.method === "POST" && c.url.endsWith("/backups/schedule")).body).toMatchObject({ archiveEnabled: true, snapshotCron: "5 1 * * *" });
  });

  it("refreshes the other place's list when one is pruned, so the where marks follow", async () => {
    const { backups } = setup();
    await backups.fetchPlaces();
    await backups.fetchBackupsList();
    calls = [];
    await backups.pruneRemote("snapshot");
    expect(calls.some((c) => c.url.endsWith("/backups?type=snapshot"))).toBe(true);
    calls = [];
    await backups.executePruneBackups();
    expect(calls.some((c) => c.url.endsWith("/backups?type=remote-snapshot"))).toBe(true);
  });

  it("shows a refusal with status 409 that is not the busy answer", async () => {
    const { backups, notify } = setup();
    await backups.fetchPlaces();
    const answer = globalThis.fetch.getMockImplementation();
    globalThis.fetch.mockImplementation((url, options = {}) => (url.endsWith("/backups/location/local") ? json({ error: "the place is being changed" }, 409) : answer(url, options)));
    await fireEvent.change(await places().findByLabelText("Kept"), { target: { value: "only" } });
    await waitFor(() => expect(notify.setError).toHaveBeenCalledWith("the place is being changed"));
  });

  it("refreshes the list there after a snapshot run, which sent the set", async () => {
    const { backups } = setup();
    await backups.fetchPlaces();
    await waitFor(() => expect(row("20261201-050000")).not.toBeNull());
    calls = [];
    await backups.executeBackupInstance();
    expect(calls.find((c) => c.url.endsWith("/backup"))?.body).toEqual({ portion: "full" });
    expect(calls.some((c) => c.url.endsWith("/backups?type=remote-snapshot"))).toBe(true);
  });

  it("cleans the remote place up on a schedule of its own, saved with how long it keeps", async () => {
    const { backups } = setup();
    await backups.fetchPlaces();
    await backups.fetchBackupSchedule();
    const there = await screen.findByLabelText("Clean-up (deletes the old ones):", { selector: "#prune-snapshot-remote-select" });
    expect(there).toHaveValue("disabled");
    expect([...there.querySelectorAll("option")].map((o) => o.textContent)).toContain("Weekly (Sunday at 4:15)");
    await fireEvent.change(there, { target: { value: "weekly" } });
    await fireEvent.click(document.getElementById("btn-save-retention-snapshot-remote"));
    await waitFor(() => expect(calls.find((c) => c.method === "POST" && c.url.endsWith("/backups/schedule"))).toBeTruthy());
    expect(calls.find((c) => c.method === "POST" && c.url.endsWith("/backups/schedule")).body.prunes).toMatchObject({
      "snapshot-remote": { enabled: true, cron: "15 4 * * 0" },
      "snapshot-local": { enabled: false }
    });
    // the numbers did not change: the place keeps following the snapshots here
    expect(calls.some((c) => c.method === "POST" && c.url.includes("/backups/retention"))).toBe(false);
  });

  it("keeps a retention for the remote place of the snapshots", async () => {
    const { backups } = setup();
    await backups.fetchPlaces();
    const section = within(document.getElementById("backup-retention-section"));
    await waitFor(() => expect(section.getByText("At the remote place")).toBeInTheDocument());
    expect(await section.findByText(/Follows the retention of the snapshots on this computer/)).toBeInTheDocument();
    const days = document.getElementById("retention-snapshot-remote-keep-days");
    await fireEvent.input(days, { target: { value: "3" } });
    await fireEvent.click(document.getElementById("btn-save-retention-snapshot-remote"));
    await waitFor(() => expect(calls.find((c) => c.method === "POST" && c.url.endsWith("/backups/retention?place=snapshot-remote"))?.body).toEqual({ keepDays: 3, keepWeekly: 4, keepMonthly: 12 }));
  });
});
